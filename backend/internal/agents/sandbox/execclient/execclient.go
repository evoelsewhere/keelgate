// Package execclient is the client of a run's sandbox exec server, for the
// binaries the harness starts in the session-manager container: keelgate-shell
// and keelgate-runtime-mcp. It finds the sandbox and runs commands in it. It
// never provisions one.
package execclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/execauth"
	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// runTokenHeader carries this run's credential to the session-manager. It must
// match sessionmanager.runTokenHeader.
const runTokenHeader = "X-Keelgate-Run-Token"

// findTimeout bounds asking the session-manager for the sandbox.
const findTimeout = 30 * time.Second

// Sandbox is where a run's exec server listens and the token it requires.
type Sandbox struct {
	Endpoint string
	Token    string
}

// Ready reports whether s names a server and its token.
func (s Sandbox) Ready() bool { return s.Endpoint != "" && s.Token != "" }

// Read reads the sandbox descriptor in the run's workspace. Missing files give
// a zero Sandbox.
func Read(workspace string) Sandbox {
	if workspace == "" {
		return Sandbox{}
	}
	dir := filepath.Join(workspace, runfs.ExecDir)
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	return Sandbox{Endpoint: read(runfs.EndpointFile), Token: read(runfs.ExecTokenFile)}
}

var errNoRun = errors.New("missing KEELGATE_SESSION_MANAGER_URL/KEELGATE_RUN_ID")

// Fetch asks the session-manager for the run's sandbox, from the environment the
// harness passes on. The bool reports whether the run has one.
func Fetch(ctx context.Context) (Sandbox, bool, error) {
	smURL, runID := os.Getenv("KEELGATE_SESSION_MANAGER_URL"), os.Getenv("KEELGATE_RUN_ID")
	if smURL == "" || runID == "" {
		return Sandbox{}, false, errNoRun
	}
	ctx, cancel := context.WithTimeout(ctx, findTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/internal/session/%s/sandbox", smURL, runID), nil)
	if err != nil {
		return Sandbox{}, false, fmt.Errorf("build sandbox request: %w", err)
	}
	req.Header.Set(runTokenHeader, os.Getenv("KEELGATE_RUN_TOKEN"))
	if tp := os.Getenv("TRACEPARENT"); tp != "" {
		req.Header.Set("traceparent", tp)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Sandbox{}, false, fmt.Errorf("get sandbox: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return Sandbox{}, false, nil
	}
	if resp.StatusCode/100 != 2 {
		return Sandbox{}, false, fmt.Errorf("get sandbox returned %d", resp.StatusCode)
	}
	var body struct {
		Endpoint  string `json:"endpoint"`
		ExecToken string `json:"exec_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return Sandbox{}, false, fmt.Errorf("decode sandbox: %w", err)
	}
	sb := Sandbox{Endpoint: body.Endpoint, Token: body.ExecToken}
	if !sb.Ready() {
		return Sandbox{}, false, errors.New("session-manager returned an incomplete sandbox")
	}
	return sb, true, nil
}

// Find is the sandbox of the run in workspace. The session-manager is asked only
// when the descriptor is missing, as the agent can delete it.
func Find(ctx context.Context, workspace string) (Sandbox, bool, error) {
	if sb := Read(workspace); sb.Ready() {
		return sb, true, nil
	}
	return Fetch(ctx)
}

// Context authenticates a call to the exec server and carries the run's trace.
func Context(ctx context.Context, token string) context.Context {
	ctx = execauth.WithToken(ctx, token)
	if tp := os.Getenv("TRACEPARENT"); tp != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "traceparent", tp)
	}
	return ctx
}

// Command is what Attach runs, through the sandbox's shell.
type Command struct {
	Command    string
	WorkingDir string
	Env        []string
}

// stdinChunk keeps a message under gRPC's default limit of 4 MiB.
const stdinChunk = 64 << 10

// Process is a command running in the sandbox.
type Process struct {
	conn   *grpc.ClientConn
	stream grpc.BidiStreamingClient[execpb.AttachRequest, execpb.ExecuteResponse]
	cancel context.CancelFunc
}

// Attach starts c in sb. Canceling ctx, or Close, kills the command.
func Attach(ctx context.Context, sb Sandbox, c Command) (*Process, error) {
	conn, err := grpc.NewClient(sb.Endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", sb.Endpoint, err)
	}
	ctx, cancel := context.WithCancel(ctx)
	p := &Process{conn: conn, cancel: cancel}
	p.stream, err = execpb.NewExecServiceClient(conn).Attach(Context(ctx, sb.Token))
	if err == nil {
		err = p.stream.Send(&execpb.AttachRequest{Input: &execpb.AttachRequest_Start{Start: &execpb.AttachStart{
			Command: c.Command, WorkingDir: c.WorkingDir, Env: c.Env,
		}}})
	}
	if err != nil {
		p.Close()
		return nil, fmt.Errorf("attach: %w", err)
	}
	return p, nil
}

// Write sends b to the command's standard input.
func (p *Process) Write(b []byte) (int, error) {
	for sent := 0; sent < len(b); sent += stdinChunk {
		chunk := b[sent:min(sent+stdinChunk, len(b))]
		if err := p.stream.Send(&execpb.AttachRequest{Input: &execpb.AttachRequest_Stdin{Stdin: chunk}}); err != nil {
			return sent, fmt.Errorf("send stdin: %w", err)
		}
	}
	return len(b), nil
}

// CloseStdin ends the command's standard input.
func (p *Process) CloseStdin() error {
	err := p.stream.Send(&execpb.AttachRequest{Input: &execpb.AttachRequest_CloseStdin{CloseStdin: true}})
	if err != nil {
		return fmt.Errorf("close stdin: %w", err)
	}
	return nil
}

// Output is a piece of a command's output, or its end.
type Output struct {
	Stdout []byte
	Stderr []byte
	Exit   *int
}

// Recv is the next output. It returns io.EOF after the exit code, and another
// error when the sandbox is lost.
func (p *Process) Recv() (Output, error) {
	resp, err := p.stream.Recv()
	if errors.Is(err, io.EOF) {
		return Output{}, io.EOF
	}
	if err != nil {
		return Output{}, fmt.Errorf("recv: %w", err)
	}
	var out Output
	switch v := resp.Output.(type) {
	case *execpb.ExecuteResponse_Stdout:
		out.Stdout = v.Stdout
	case *execpb.ExecuteResponse_Stderr:
		out.Stderr = v.Stderr
	case *execpb.ExecuteResponse_ExitCode:
		code := int(v.ExitCode)
		out.Exit = &code
	}
	return out, nil
}

// Close kills the command when it still runs.
func (p *Process) Close() {
	p.cancel()
	_ = p.conn.Close()
}
