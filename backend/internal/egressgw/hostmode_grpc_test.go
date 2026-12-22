package egressgw

import (
	"net"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

// An agent's OTLP exporter speaks gRPC without TLS. The proxy carries the call and its status to the collector, and none
// of the agent's credentials.
func TestPlatformHandler_GRPCRoute(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	const export = "/opentelemetry.proto.collector.trace.v1.TraceService/Export"

	got := make(chan metadata.MD, 2)
	collector := grpc.NewServer(grpc.UnknownServiceHandler(func(_ any, stream grpc.ServerStream) error {
		md, _ := metadata.FromIncomingContext(stream.Context())
		if err := stream.RecvMsg(&emptypb.Empty{}); err != nil {
			return err
		}
		got <- md
		if method, _ := grpc.MethodFromServerStream(stream); method != export {
			return status.Error(codes.ResourceExhausted, "slow down")
		}
		return stream.SendMsg(&emptypb.Empty{})
	}))
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = collector.Serve(lis) }()
	t.Cleanup(collector.Stop)

	route := PlatformRoute{Alias: "telemetry", Port: 4317, Upstream: &url.URL{Scheme: "http", Host: lis.Addr().String()}, NoToken: true, GRPC: true}
	srv := httptest.NewUnstartedServer(NewPlatformHandler(h.gate, route, NewGRPCTransport(), quietLogger()))
	srv.Config.Protocols = GRPCListenerProtocols()
	srv.Start()
	t.Cleanup(srv.Close)

	conn, err := grpc.NewClient(strings.TrimPrefix(srv.URL, "http://"), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer agent-chosen")

	if err := conn.Invoke(ctx, export, &emptypb.Empty{}, &emptypb.Empty{}); err != nil {
		t.Fatalf("export: %v", err)
	}
	md := <-got
	if len(md.Get("authorization")) != 0 {
		t.Errorf("the collector saw the agent's credentials: %v", md)
	}
	if a := md.Get(":authority"); len(a) != 1 || a[0] != "telemetry:4317" {
		t.Errorf("authority = %v, want the route's own", a)
	}

	// The collector's own refusal reaches the exporter, which backs off on it.
	if err := conn.Invoke(ctx, export+"2", &emptypb.Empty{}, &emptypb.Empty{}); status.Code(err) != codes.ResourceExhausted {
		t.Errorf("a refused export = %v, want the collector's status", err)
	}

	h.policy.decision = PolicyVerdict{Reason: "deny:no_route_match"}
	if err := conn.Invoke(ctx, export, &emptypb.Empty{}, &emptypb.Empty{}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("a call policy denies = %v, want PermissionDenied", err)
	}
	if h.tokens.calls.Load() != 0 {
		t.Error("a token was requested for the collector")
	}
}
