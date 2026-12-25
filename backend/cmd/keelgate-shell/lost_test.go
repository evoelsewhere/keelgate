package main

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
)

// scriptedSandbox is an exec server that answers each command with answer.
type scriptedSandbox struct {
	execpb.UnimplementedExecServiceServer
	commands atomic.Int32
	answer   func(grpc.ServerStreamingServer[execpb.ExecuteResponse]) error
}

func (s *scriptedSandbox) Execute(_ *execpb.ExecuteRequest, stream grpc.ServerStreamingServer[execpb.ExecuteResponse]) error {
	s.commands.Add(1)
	return s.answer(stream)
}

func serveSandbox(t *testing.T, answer func(grpc.ServerStreamingServer[execpb.ExecuteResponse]) error) (*scriptedSandbox, string) {
	t.Helper()
	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	sandbox := &scriptedSandbox{answer: answer}
	srv := grpc.NewServer()
	execpb.RegisterExecServiceServer(srv, sandbox)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return sandbox, lis.Addr().String()
}

func finished(stream grpc.ServerStreamingServer[execpb.ExecuteResponse]) error {
	return stream.Send(&execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_ExitCode{}})
}

var errGone = status.Error(codes.Unavailable, "transport is closing")

// A command must not take effect twice, so one whose sandbox goes away while it runs is reported and not run again.
// One that no sandbox started runs in the replacement.
func TestLostSandbox(t *testing.T) {
	tests := []struct {
		name string
		lost func(grpc.ServerStreamingServer[execpb.ExecuteResponse]) error
		// again is how often the replacement runs the command.
		again int32
	}{
		{"after some output", func(stream grpc.ServerStreamingServer[execpb.ExecuteResponse]) error {
			if err := stream.Send(&execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_Stdout{Stdout: []byte("pushed\n")}}); err != nil {
				return err
			}
			return errGone
		}, 0},
		{"after a silent start", func(stream grpc.ServerStreamingServer[execpb.ExecuteResponse]) error {
			if err := stream.Send(&execpb.ExecuteResponse{}); err != nil {
				return err
			}
			return errGone
		}, 0},
		{"before the start", func(grpc.ServerStreamingServer[execpb.ExecuteResponse]) error { return errGone }, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, first := serveSandbox(t, tt.lost)
			second, replacement := serveSandbox(t, finished)
			ws := t.TempDir()
			describe := func(endpoint string) {
				dir := filepath.Join(ws, ".sandbox-exec")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Error(err)
				}
				for name, content := range map[string]string{"endpoint": endpoint, "exec-token": "tok"} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
						t.Error(err)
					}
				}
			}
			describe(first)
			var provisions atomic.Int32
			sm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				provisions.Add(1)
				describe(replacement)
				w.WriteHeader(http.StatusOK)
			}))
			defer sm.Close()

			cmd := exec.CommandContext(t.Context(), os.Args[0], "-c", "git push")
			cmd.Env = append(os.Environ(), "KEELGATE_SHELL_TEST_MAIN=1", "WORKSPACE="+ws,
				"KEELGATE_SESSION_MANAGER_URL="+sm.URL, "KEELGATE_RUN_ID=run-1")
			var stderr strings.Builder
			cmd.Stderr = &stderr
			err := cmd.Run()
			var exitErr *exec.ExitError
			if err != nil && !errors.As(err, &exitErr) {
				t.Fatalf("run keelgate-shell: %v", err)
			}

			if got := second.commands.Load(); got != tt.again {
				t.Errorf("the replacement ran the command %d times, want %d", got, tt.again)
			}
			if provisions.Load() != 1 {
				t.Errorf("provisions = %d, want one, so that the next command finds a sandbox", provisions.Load())
			}
			if failed := err != nil; failed != (tt.again == 0) {
				t.Errorf("exit = %v, stderr %q", err, stderr.String())
			}
			if tt.again == 0 && !strings.Contains(stderr.String(), "not run again") {
				t.Errorf("stderr = %q, want it to say that the command was not run again", stderr.String())
			}
		})
	}
}
