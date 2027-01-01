package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/execclient"
	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// attachServer serves the exec service behind the token check, as main does.
func attachServer(t *testing.T) execclient.Sandbox {
	t.Helper()
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer(grpc.StreamInterceptor(requireExecTokenStream("tok")))
	execpb.RegisterExecServiceServer(srv, &execServer{})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return execclient.Sandbox{Endpoint: lis.Addr().String(), Token: "tok"}
}

func drain(p *execclient.Process) (stdout, stderr string, exit int, err error) {
	exit = -1
	for {
		out, err := p.Recv()
		if errors.Is(err, io.EOF) {
			return stdout, stderr, exit, nil
		}
		if err != nil {
			return stdout, stderr, exit, err
		}
		stdout, stderr = stdout+string(out.Stdout), stderr+string(out.Stderr)
		if out.Exit != nil {
			exit = *out.Exit
		}
	}
}

func TestAttach(t *testing.T) {
	sb := attachServer(t)
	t.Setenv("SHELL", "/bin/sh")
	big := strings.Repeat("x", 6<<20)
	for _, tc := range []struct {
		name, command, stdin, stdout, stderr string
		env                                  []string
		exit                                 int
	}{
		{name: "stdin reaches the command", command: "cat; echo err >&2; exit 2", stdin: "hello", stdout: "hello", stderr: "err\n", exit: 2},
		{name: "more than one message of input", command: "wc -c", stdin: big, stdout: strconv.Itoa(len(big)) + "\n"},
		{name: "a command that reads nothing", command: "echo done", stdin: big, stdout: "done\n"},
		{name: "the env filter applies", command: `echo "$A|$LD_PRELOAD"`, env: []string{"A=1", "LD_PRELOAD=/x.so"}, stdout: "1|\n"},
		{name: "the token is not in the environment", command: `echo "[$SANDBOX_EXEC_TOKEN]"`, stdout: "[]\n"},
		{name: "a child that keeps the pipes does not hold the stream", command: "sleep 30 & echo up", stdout: "up\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			p, err := execclient.Attach(ctx, sb, execclient.Command{Command: tc.command, Env: tc.env})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			go func() {
				if _, err := p.Write([]byte(tc.stdin)); err == nil {
					_ = p.CloseStdin()
				}
			}()
			stdout, stderr, exit, err := drain(p)
			if err != nil || stdout != tc.stdout || stderr != tc.stderr || exit != tc.exit {
				t.Errorf("got %q %q %d %v, want %q %q %d", stdout, stderr, exit, err, tc.stdout, tc.stderr, tc.exit)
			}
		})
	}
}

// The end of the stream kills the command and what it started.
func TestAttach_KillsTheProcessGroup(t *testing.T) {
	sb := attachServer(t)
	p, err := execclient.Attach(context.Background(), sb, execclient.Command{Command: "sleep 60 & echo $!; wait"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Recv()
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out.Stdout)))
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
	for range 100 {
		// A killed process without a parent to reap it stays as a zombie.
		if syscall.Kill(pid, 0) != nil || isZombie(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("process %d still runs", pid)
}

func TestAttach_WrongToken(t *testing.T) {
	sb := attachServer(t)
	sb.Token = "wrong"
	p, err := execclient.Attach(context.Background(), sb, execclient.Command{Command: "echo ran"})
	if err == nil {
		defer p.Close()
		_, err = p.Recv()
	}
	// A send can fail before the status arrives, which reads as EOF.
	if err == nil || (status.Code(errors.Unwrap(err)) != codes.Unauthenticated && !errors.Is(err, io.EOF)) {
		t.Errorf("err = %v, want Unauthenticated", err)
	}
}

func isZombie(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	return err != nil || strings.Contains(string(data), ") Z ")
}

// A plugin's hook or server finds the tools of the environment, as the agent's
// commands do.
func TestAttach_FindsTheEnvironmentsTools(t *testing.T) {
	sb := attachServer(t)
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv(software.PathVariable, "/opt/tools/exports")
	p, err := execclient.Attach(t.Context(), sb, execclient.Command{Command: `echo "$PATH"`})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if out, _, _, err := drain(p); err != nil || !strings.HasPrefix(out, "/opt/tools/exports:") {
		t.Errorf("PATH = %q, %v", out, err)
	}
}

// A caller asks for a directory the sandbox does not have: one a command removed, or one that only the agent's
// container has. The command runs in the server's own directory, where relative paths mean other files, so the first
// thing on stderr says so.
func TestMissingWorkingDirectoryIsSaid(t *testing.T) {
	sb := attachServer(t)
	t.Setenv("SHELL", "/bin/sh")
	server, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	existing := t.TempDir()
	missing := filepath.Join(existing, "gone")

	runners := map[string]func(t *testing.T, dir string) (stdout, stderr string){
		"Execute": func(t *testing.T, dir string) (string, string) {
			stream := &recordingExecStream{}
			executed(t, "pwd; echo own >&2", dir, stream)
			stdout, _ := stream.result(t)
			var stderr strings.Builder
			for _, resp := range stream.responses {
				stderr.Write(resp.GetStderr())
			}
			return stdout, stderr.String()
		},
		"Attach": func(t *testing.T, dir string) (string, string) {
			p, err := execclient.Attach(t.Context(), sb, execclient.Command{Command: "pwd; echo own >&2", WorkingDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			stdout, stderr, _, err := drain(p)
			if err != nil {
				t.Fatal(err)
			}
			return stdout, stderr
		},
	}
	for name, run := range runners {
		t.Run(name, func(t *testing.T) {
			stdout, stderr := run(t, missing)
			if stdout != server+"\n" {
				t.Errorf("stdout = %q, want the command to run in %s", stdout, server)
			}
			notice, own, _ := strings.Cut(stderr, "\n")
			for _, want := range []string{missing, "no such file or directory", "runs in " + server} {
				if !strings.Contains(notice, want) {
					t.Errorf("first line of stderr = %q, want it to contain %q", notice, want)
				}
			}
			if own != "own\n" {
				t.Errorf("stderr after the first line = %q, want the command's own", own)
			}

			if stdout, stderr := run(t, existing); stdout != existing+"\n" || stderr != "own\n" {
				t.Errorf("with an existing directory got %q and %q, want only the command's own output", stdout, stderr)
			}
		})
	}
}
