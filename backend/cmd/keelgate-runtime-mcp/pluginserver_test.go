package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/pluginfile"
	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"google.golang.org/grpc"
)

// fakeProgram is a sandbox whose only program is an MCP server.
type fakeProgram struct {
	execpb.UnimplementedExecServiceServer
	starts   atomic.Int32
	commands atomic.Value
}

func (f *fakeProgram) Attach(stream grpc.BidiStreamingServer[execpb.AttachRequest, execpb.ExecuteResponse]) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	n := f.starts.Add(1)
	f.commands.Store(first.GetStart().Command)
	var pending []byte
	for {
		req, err := stream.Recv()
		if err != nil {
			return nil
		}
		pending = append(pending, req.GetStdin()...)
		for {
			i := bytes.IndexByte(pending, '\n')
			if i < 0 {
				break
			}
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params struct {
					Name string `json:"name"`
				} `json:"params"`
			}
			if err := json.Unmarshal(pending[:i], &msg); err != nil {
				return err
			}
			pending = pending[i+1:]
			if msg.ID == nil {
				continue
			}
			if msg.Params.Name == "die" {
				_ = stream.Send(&execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_Stderr{Stderr: []byte("boom\n")}})
				return stream.Send(&execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_ExitCode{ExitCode: 3}})
			}
			result := `{}`
			switch msg.Method {
			case "tools/list":
				result = `{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]}`
			case "tools/call":
				result = `{"content":[{"type":"text","text":"start ` + strconv.Itoa(int(n)) + `"}]}`
			}
			// Noise, a ping of the server's own, then the answer in two pieces.
			out := "starting up\n" + `{"jsonrpc":"2.0","id":"p","method":"ping"}` + "\n" + `{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"result":` + result + "}\n"
			for _, piece := range []string{out[:20], out[20:]} {
				if err := stream.Send(&execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_Stdout{Stdout: []byte(piece)}}); err != nil {
					return err
				}
			}
		}
	}
}

func startFakeSandbox(t *testing.T, ws string) (*fakeProgram, func()) {
	t.Helper()
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeProgram{}
	srv := grpc.NewServer()
	execpb.RegisterExecServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	dir := filepath.Join(ws, runfs.ExecDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{runfs.EndpointFile: lis.Addr().String(), runfs.ExecTokenFile: "tok"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return fake, srv.Stop
}

func ask(s *pluginServer, tool, args string) (string, bool) {
	resp := s.handle(jsonRPCRequest{JSONRPC: "2.0", ID: 1, Method: "tools/call", Params: json.RawMessage(`{"name":"` + tool + `","arguments":` + args + `}`)})
	data, _ := json.Marshal(resp.Result)
	return string(data), strings.Contains(string(data), `"isError":true`)
}

func TestPluginServer(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "run-1")
	if err := os.MkdirAll(runfs.ConfigDir(ws), 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(pluginfile.File{Servers: []pluginfile.Server{{Name: "db", Plugin: "p", Root: "/plugins/p", Command: "run"}}})
	if err := os.WriteFile(pluginfile.Path(ws), data, 0o600); err != nil {
		t.Fatal(err)
	}
	sm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s: the stand-in must never provision", r.Method, r.URL.Path)
		}
		http.NotFound(w, r)
	}))
	defer sm.Close()
	t.Setenv("KEELGATE_SESSION_MANAGER_URL", sm.URL)
	t.Setenv("KEELGATE_RUN_ID", "run-1")
	s := &pluginServer{workspace: ws, name: "db"}
	defer s.stop(nil)

	if out, isErr := ask(s, "list_tools", "{}"); !isErr || !strings.Contains(out, "provision_sandbox") {
		t.Errorf("without a sandbox: %s", out)
	}
	_, stop := startFakeSandbox(t, ws)
	if out, isErr := ask(s, "list_tools", "{}"); isErr || !strings.Contains(out, `echo`) {
		t.Errorf("list_tools: %s", out)
	}
	if out, isErr := ask(s, "call_tool", `{"name":"echo","arguments":{}}`); isErr || !strings.Contains(out, "start 1") {
		t.Errorf("call_tool: %s", out)
	}
	if out, isErr := ask(s, "call_tool", `{"name":"die"}`); !isErr || !strings.Contains(out, "code 3") || !strings.Contains(out, "boom") {
		t.Errorf("a server that exits: %s", out)
	}
	// A new sandbox gets a new program.
	stop()
	fresh, _ := startFakeSandbox(t, ws)
	if out, isErr := ask(s, "call_tool", `{"name":"echo"}`); isErr || fresh.starts.Load() != 1 {
		t.Errorf("after a replaced sandbox: %s", out)
	}
}

// The sandbox's shell fills the variables, and no value can end its word.
func TestPluginCommand(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	ws := t.TempDir()
	command := pluginCommand(ws, pluginfile.Server{
		Command: "sh", Root: ws,
		Args: []string{"-c", `printf '%s|%s|%s|%s' "$1" "$2" "$A" "$PWD"`, "x", "${CLAUDE_PLUGIN_ROOT}/a b", `'; exit 7; '`},
		Env:  []pluginfile.EnvVar{{Name: "A", Value: "${TOKEN:-none}-$(id)"}, {Name: "B; exit 8", Value: "x"}},
		Cwd:  "${CLAUDE_PLUGIN_ROOT}",
	})
	cmd := exec.Command(sh, "-c", command)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "CLAUDE_PLUGIN_ROOT=" + ws}
	got, err := cmd.Output()
	if want := ws + "/a b|'; exit 7; '|none-$(id)|" + ws; err != nil || string(got) != want {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

// A value from a variable is exported only when the sandbox has the variable.
func TestPluginCommand_Variable(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	ws := t.TempDir()
	command := pluginCommand(ws, pluginfile.Server{
		Command: "sh", Root: ws, Args: []string{"-c", `printf '%s|%s|%s' "${A-unset}" "${B-unset}" "${C-unset}"`},
		Env: []pluginfile.EnvVar{{Name: "A", Variable: "SRC"}, {Name: "B", Variable: "MISSING"}, {Name: "C", Variable: "EMPTY"}},
	})
	cmd := exec.Command(sh, "-c", command)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "SRC=a'b $(id)", "EMPTY="}
	got, err := cmd.Output()
	if want := "a'b $(id)|unset|"; err != nil || string(got) != want {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}
