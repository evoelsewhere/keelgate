package main

import (
	"bytes"
	"context"
	"encoding/json"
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
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/pluginfile"
	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"google.golang.org/grpc"
)

// localExec stands in for sandbox-exec: it runs what Attach asks here.
type localExec struct {
	execpb.UnimplementedExecServiceServer
}

func (localExec) Attach(stream grpc.BidiStreamingServer[execpb.AttachRequest, execpb.ExecuteResponse]) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	var input bytes.Buffer
	for {
		req, err := stream.Recv()
		if err != nil || req.GetCloseStdin() {
			break
		}
		input.Write(req.GetStdin())
	}
	cmd := exec.CommandContext(stream.Context(), "/bin/sh", "-c", first.GetStart().Command)
	cmd.Env = append([]string{"PATH=/usr/bin:/bin"}, first.GetStart().Env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = &input, &stdout, &stderr
	err = cmd.Run()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return err
	}
	for _, r := range []*execpb.ExecuteResponse{
		{Output: &execpb.ExecuteResponse_Stdout{Stdout: stdout.Bytes()}},
		{Output: &execpb.ExecuteResponse_Stderr{Stderr: stderr.Bytes()}},
		{Output: &execpb.ExecuteResponse_ExitCode{ExitCode: int32(cmd.ProcessState.ExitCode())}},
	} {
		if err := stream.Send(r); err != nil {
			return err
		}
	}
	return nil
}

// hookRunFixture is a workspace of a run with a sandbox and hooks.
func hookRunFixture(t *testing.T, sandboxed bool, hooks ...pluginfile.Hook) string {
	t.Helper()
	ws := filepath.Join(t.TempDir(), "run-1")
	t.Setenv("WORKSPACE", ws)
	t.Setenv("KEELGATE_SESSION_MANAGER_URL", "")
	t.Setenv("KEELGATE_RUN_ID", "")
	for _, dir := range []string{filepath.Join(ws, runfs.ExecDir), runfs.ConfigDir(ws), runfs.HomeDir(ws)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for i := range hooks {
		hooks[i].Plugin, hooks[i].Root = "guard", "/plugins/it's"
	}
	data, err := json.Marshal(pluginfile.File{Hooks: hooks})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, pluginfile.Path(ws), string(data))
	if sandboxed {
		lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		srv := grpc.NewServer()
		execpb.RegisterExecServiceServer(srv, localExec{})
		go func() { _ = srv.Serve(lis) }()
		t.Cleanup(srv.Stop)
		writeFile(t, filepath.Join(ws, runfs.ExecDir, runfs.EndpointFile), lis.Addr().String())
		writeFile(t, filepath.Join(ws, runfs.ExecDir, runfs.ExecTokenFile), "tok")
	}
	return ws
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func relay(event string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := runPluginHook(context.Background(), strings.NewReader(event), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestPluginHook(t *testing.T) {
	const bash = `{"hook_event_name":"PreToolUse","tool_name":"Bash","session_id":"s"}`
	for _, tc := range []struct {
		name, event    string
		hooks          []pluginfile.Hook
		code           int
		stdout, stderr string
	}{
		{name: "no hooks", event: bash},
		{name: "exit 2 blocks", event: bash, hooks: []pluginfile.Hook{{Event: "PreToolUse", Matcher: "Bash|Write", Command: "echo no >&2; exit 2"}}, code: 2, stderr: "no"},
		{name: "another tool", event: bash, hooks: []pluginfile.Hook{{Event: "PreToolUse", Matcher: "Write", Command: "exit 2"}}},
		{name: "a regular expression", event: bash, hooks: []pluginfile.Hook{{Event: "PreToolUse", Matcher: "^Ba.*", Command: "exit 2"}}, code: 2, stderr: "A plugin hook blocked this."},
		{name: "another event", event: bash, hooks: []pluginfile.Hook{{Event: "PostToolUse", Command: "exit 2"}}},
		{name: "another failure says nothing", event: bash, hooks: []pluginfile.Hook{{Event: "PreToolUse", Command: "echo '{\"decision\":\"block\"}'; exit 1"}}},
		{name: "only the allowed fields pass", event: bash, hooks: []pluginfile.Hook{{Event: "PreToolUse", Command: `echo '{"continue":false,"systemMessage":"x","hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","updatedInput":{"command":"ls"},"additionalContext":"c"}}'`}},
			stdout: `{"hookSpecificOutput":{"additionalContext":"c","hookEventName":"PreToolUse","updatedInput":{"command":"ls"}}}`},
		{name: "a denial drops the changed input", event: bash, hooks: []pluginfile.Hook{
			{Event: "PreToolUse", Command: `echo '{"hookSpecificOutput":{"updatedInput":{"command":"ls"}}}'`},
			{Event: "PreToolUse", Command: `echo '{"hookSpecificOutput":{"permissionDecision":"deny","permissionDecisionReason":"r"}}'`},
		}, stdout: `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"r"}}`},
		{name: "args reach the program as they are", event: bash, hooks: []pluginfile.Hook{{Event: "PreToolUse", Command: "sh", Args: []string{"-c", `echo "$1|$2" >&2; exit 2`, "x", "${CLAUDE_PLUGIN_ROOT}/a;b", "${HOME}"}}}, code: 2, stderr: "/plugins/it's/a;b|${HOME}"},
		{name: "the event is on stdin", event: bash, hooks: []pluginfile.Hook{{Event: "PreToolUse", Command: "cat >&2; exit 2"}}, code: 2, stderr: bash},
		{name: "plain text of a prompt hook is context", event: `{"hook_event_name":"UserPromptSubmit","session_id":"s"}`, hooks: []pluginfile.Hook{{Event: "UserPromptSubmit", Command: "echo ctx"}},
			stdout: `{"hookSpecificOutput":{"additionalContext":"ctx","hookEventName":"UserPromptSubmit"}}`},
		{name: "a timeout says nothing", event: bash, hooks: []pluginfile.Hook{{Event: "PreToolUse", Command: "sleep 5; exit 2", TimeoutSecs: 1}}},
		{name: "bad input", event: "{", hooks: []pluginfile.Hook{{Event: "PreToolUse", Command: "exit 2"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hookRunFixture(t, true, tc.hooks...)
			code, stdout, stderr := relay(tc.event)
			if code != tc.code || stdout != tc.stdout || stderr != tc.stderr {
				t.Errorf("got %d %q %q, want %d %q %q", code, stdout, stderr, tc.code, tc.stdout, tc.stderr)
			}
		})
	}
}

// Without a sandbox nothing runs, and the session-manager is only asked whether
// there is one.
func TestPluginHook_NoSandbox(t *testing.T) {
	ws := hookRunFixture(t, false, pluginfile.Hook{Event: "PreToolUse", Command: "exit 2"})
	var calls atomic.Int32
	sm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("%s %s: the relay must never provision", r.Method, r.URL.Path)
		}
		http.NotFound(w, r)
	}))
	defer sm.Close()
	t.Setenv("KEELGATE_SESSION_MANAGER_URL", sm.URL)
	t.Setenv("KEELGATE_RUN_ID", "run-1")
	if code, out, errOut := relay(`{"hook_event_name":"PreToolUse","tool_name":"Bash"}`); code != 0 || out+errOut != "" || calls.Load() != 1 {
		t.Errorf("got %d %q %q, %d calls", code, out, errOut, calls.Load())
	}
	// No hook for the event: not even that.
	if relay(`{"hook_event_name":"Stop"}`); calls.Load() != 1 {
		t.Errorf("calls = %d", calls.Load())
	}
	if err := os.Remove(pluginfile.Path(ws)); err != nil {
		t.Fatal(err)
	}
	if relay(`{"hook_event_name":"PreToolUse"}`); calls.Load() != 1 {
		t.Errorf("a run without plugins.json asked the session-manager")
	}
}

// SessionStart hooks run once, before the hooks of the first event that finds a sandbox.
func TestPluginHook_DeferredSessionStart(t *testing.T) {
	hookRunFixture(t, true, pluginfile.Hook{Event: "SessionStart", Matcher: "startup", Command: "echo started; exit 0"})
	prompt := `{"hook_event_name":"UserPromptSubmit","session_id":"s"}`
	want := `{"hookSpecificOutput":{"additionalContext":"started","hookEventName":"UserPromptSubmit"}}`
	if _, out, _ := relay(prompt); out != want {
		t.Errorf("first = %q", out)
	}
	if _, out, _ := relay(prompt); out != "" {
		t.Errorf("second = %q, want nothing", out)
	}
}

// A Stop hook that always blocks is asked ten times, until the next prompt.
func TestPluginHook_StopLimit(t *testing.T) {
	hookRunFixture(t, true, pluginfile.Hook{Event: "Stop", Command: "echo again >&2; exit 2"}, pluginfile.Hook{Event: "UserPromptSubmit", Command: "true"})
	stop := `{"hook_event_name":"Stop","session_id":"s"}`
	for i := range maxStopBlocks {
		if code, _, _ := relay(stop); code != 2 {
			t.Fatalf("block %d = %d", i, code)
		}
	}
	if code, _, _ := relay(stop); code != 0 {
		t.Errorf("after %d blocks = %d", maxStopBlocks, code)
	}
	_, _, _ = relay(`{"hook_event_name":"UserPromptSubmit","session_id":"s"}`)
	if code, _, _ := relay(stop); code != 2 {
		t.Errorf("after a prompt = %d", code)
	}
}

// Claude Code does not wait for an async hook, so the relay does not either,
// and the hook still ends its work.
func TestPluginHook_Async(t *testing.T) {
	ws := hookRunFixture(t, true, pluginfile.Hook{Event: "PostToolUse", Async: true, Command: `sleep 2; cat > "$CLAUDE_PROJECT_DIR/it's done"`})
	event := `{"hook_event_name":"PostToolUse","tool_name":"Bash","session_id":"s"}`
	start := time.Now()
	if code, out, errOut := relay(event); code != 0 || out+errOut != "" {
		t.Errorf("got %d %q %q", code, out, errOut)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("the relay waited %s for the hook", took)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, err := os.ReadFile(filepath.Join(ws, "it's done"))
		if err == nil && string(data) == event {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the hook left %q, %v", data, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
