package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/execauth"
	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
)

// ExecRunner runs a command in a sandbox through its sandbox-exec.
type ExecRunner struct{}

// Run runs command and returns its exit code and the end of its output. An error means the sandbox did not say how
// the command ended; the output is what came before.
func (ExecRunner) Run(ctx context.Context, endpoint, token, command string) (int, string, error) {
	var out tail
	code, err := execute(ctx, endpoint, token, command, out.add, out.add)
	return code, out.String(), err
}

// RunSplit is Run for a command whose standard output matters by itself.
func (ExecRunner) RunSplit(ctx context.Context, endpoint, token, command string) (splitOutput, error) {
	var out splitCollector
	code, err := execute(ctx, endpoint, token, command, out.stdout, out.stderr)
	return out.result(code), err
}

// execute runs command through the sandbox's sandbox-exec, hands on what it writes and returns its exit code.
func execute(ctx context.Context, endpoint, token, command string, stdout, stderr func([]byte)) (int, error) {
	conn, err := grpc.NewClient(endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()))
	if err != nil {
		return 0, fmt.Errorf("dial the sandbox: %w", err)
	}
	defer func() { _ = conn.Close() }()
	stream, err := execpb.NewExecServiceClient(conn).Execute(execauth.AsPlatform(execauth.WithToken(ctx, token)), &execpb.ExecuteRequest{Command: command})
	if err != nil {
		return 0, fmt.Errorf("execute: %w", err)
	}
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return 0, errors.New("the stream ended without an exit code")
		}
		if err != nil {
			return 0, fmt.Errorf("receive: %w", err)
		}
		switch v := resp.Output.(type) {
		case *execpb.ExecuteResponse_Stdout:
			stdout(v.Stdout)
		case *execpb.ExecuteResponse_Stderr:
			stderr(v.Stderr)
		case *execpb.ExecuteResponse_ExitCode:
			return int(v.ExitCode), nil
		}
	}
}

// tail keeps the last setupOutputBytes of what is added.
type tail struct{ b []byte }

func (t *tail) add(p []byte) {
	t.b = append(t.b, p...)
	if n := len(t.b) - setupOutputBytes; n > 0 {
		t.b = append(t.b[:0], t.b[n:]...)
	}
}

// String is the kept output as text the database takes: valid UTF-8 without NUL.
func (t *tail) String() string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(string(t.b), ""), "\x00", ""))
}
