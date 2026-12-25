package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// outputDrain is how long after a command exits its output is still read, for
// a background process that keeps the pipes open.
const outputDrain = time.Second

// Attach runs a command with standard input, for plugin hooks and local MCP
// servers. The stream interceptor has checked the exec token. Unlike Execute it
// announces no repository skills: the output is read by a program, not by the
// agent.
func (s *execServer) Attach(stream grpc.BidiStreamingServer[execpb.AttachRequest, execpb.ExecuteResponse]) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	start := first.GetStart()
	if start == nil || start.Command == "" {
		return status.Error(codes.InvalidArgument, "the first message must be start with a command")
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}

	cmd := exec.CommandContext(stream.Context(), shell, "-c", start.Command) // #nosec G204 G702 -- running the caller's command is the purpose, and the caller holds the run's exec token
	if start.WorkingDir != "" {
		if _, statErr := os.Stat(start.WorkingDir); statErr == nil {
			cmd.Dir = start.WorkingDir
		}
	}
	cmd.Env = sandboxCommandEnv(start.Env)
	killGroupOnCancel(cmd)
	cmd.WaitDelay = outputDrain

	out := &lockedSender{send: stream.Send}
	cmd.Stdout = streamWriter{out, func(b []byte) *execpb.ExecuteResponse {
		return &execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_Stdout{Stdout: b}}
	}}
	cmd.Stderr = streamWriter{out, func(b []byte) *execpb.ExecuteResponse {
		return &execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_Stderr{Stderr: b}}
	}}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return status.Errorf(codes.Internal, "stdin pipe: %v", err)
	}
	if err = cmd.Start(); err != nil {
		return status.Errorf(codes.Internal, "start: %v", err)
	}
	defer func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }()
	go feedStdin(stream.Recv, stdin)

	err = cmd.Wait()
	// A send that failed means the caller is gone.
	if ctxErr := stream.Context().Err(); ctxErr != nil {
		return status.FromContextError(ctxErr).Err()
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) && !errors.Is(err, exec.ErrWaitDelay) {
		return status.Errorf(codes.Internal, "wait: %v", err)
	}
	return out.Send(&execpb.ExecuteResponse{
		Output: &execpb.ExecuteResponse_ExitCode{ExitCode: exitCode32(cmd.ProcessState.ExitCode())},
	})
}

// killGroupOnCancel gives the command its own process group, so that its children go with it when it is cancelled.
func killGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// exitCode32 is an exit code, which is -1 for a signal and at most 255 otherwise.
func exitCode32(code int) int32 {
	return int32(min(max(code, -1), 255))
}

// feedStdin writes the caller's input to the command until the caller closes it
// or goes away. A command that stops reading holds back the caller.
func feedStdin(recv func() (*execpb.AttachRequest, error), stdin io.WriteCloser) {
	defer func() { _ = stdin.Close() }()
	for {
		req, err := recv()
		if err != nil || req.GetCloseStdin() {
			return
		}
		if _, err := stdin.Write(req.GetStdin()); err != nil {
			return
		}
	}
}

// streamWriter sends what a command writes.
type streamWriter struct {
	out  *lockedSender
	wrap func([]byte) *execpb.ExecuteResponse
}

func (w streamWriter) Write(p []byte) (int, error) {
	// The message may be kept after Send returns, and p is reused.
	if err := w.out.Send(w.wrap(append([]byte(nil), p...))); err != nil {
		return 0, err
	}
	return len(p), nil
}
