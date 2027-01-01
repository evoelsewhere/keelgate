package main

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/execauth"
	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/propagation"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func main() {
	port := os.Getenv("SANDBOX_EXEC_PORT")
	if port == "" {
		port = "50051"
	}

	// HOME, TMPDIR and caches go to this sandbox's local disk, off the shared workspace volume.
	if err := setRunHome(); err != nil {
		// Not fatal: HOME stays at the image's home, in the container's own filesystem.
		// The workspace subpath mount is the isolation boundary, and this fallback does not touch it.
		log.Printf("sandbox-exec: run home not set, falling back to default HOME: %v", err)
	}

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", ":"+port)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}

	// Every container on the tenant network can reach the exec port, and nothing in
	// front of it authenticates the caller. This token is what distinguishes this run from its siblings.
	execToken := os.Getenv(execauth.TokenEnv)
	if execToken == "" {
		log.Fatalf("%s is not set: refusing to serve an unauthenticated exec server", execauth.TokenEnv)
	}
	if err := hideEnviron(); err != nil {
		log.Fatalf("hide environ: %v", err)
	}

	srv := grpc.NewServer(
		// Propagation only: sandbox-exec exports no spans.
		grpc.StatsHandler(otelgrpc.NewServerHandler(otelgrpc.WithPropagators(propagation.TraceContext{}))),
		grpc.StreamInterceptor(requireExecTokenStream(execToken)),
		grpc.UnaryInterceptor(requireExecTokenUnary(execToken)),
	)
	execpb.RegisterExecServiceServer(srv, &execServer{skills: newSkillAnnouncer(os.Getenv("WORKSPACE"))})

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-quit
		srv.GracefulStop()
	}()

	log.Printf("sandbox-exec listening on :%s", port) //nolint:gosec
	if err := srv.Serve(lis); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

var errUnauthenticated = status.Error(codes.Unauthenticated, "missing or invalid sandbox exec token")

// requireExecToken reports whether the call presented the run's token. Constant
// time, since a caller can retry freely.
func requireExecToken(ctx context.Context, want []byte) bool {
	got, ok := execauth.TokenFrom(ctx)
	return ok && subtle.ConstantTimeCompare([]byte(got), want) == 1
}

// requireExecTokenStream guards the streaming surface.
func requireExecTokenStream(want string) grpc.StreamServerInterceptor {
	wantBytes := []byte(want)
	return func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if !requireExecToken(ss.Context(), wantBytes) {
			return errUnauthenticated
		}
		return handler(srv, ss)
	}
}

// requireExecTokenUnary guards the unary surface. ExecService has no unary RPC
// today; this is here so adding one cannot land unauthenticated.
func requireExecTokenUnary(want string) grpc.UnaryServerInterceptor {
	wantBytes := []byte(want)
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if !requireExecToken(ctx, wantBytes) {
			return nil, errUnauthenticated
		}
		return handler(ctx, req)
	}
}

type execServer struct {
	execpb.UnimplementedExecServiceServer
	skills *skillAnnouncer
}

func (s *execServer) Execute(req *execpb.ExecuteRequest, stream grpc.ServerStreamingServer[execpb.ExecuteResponse]) error {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}

	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-c", req.Command) //nolint:gosec
	dirNotice := setDirOrNotice(cmd, req.WorkingDir)
	cmd.Env = sandboxCommandEnv(req.Env)
	killGroupOnCancel(cmd)

	// gRPC forbids concurrent Send on one stream, so both pipes share a lock
	out := &lockedSender{send: stream.Send}
	// A setup script or a probe must not use up what the agent is told once.
	skills := s.skills
	if execauth.ByPlatform(stream.Context()) {
		skills = nil
	}
	// Repository skills held back by a large output go first.
	if err := skills.sendHeld(out.sendText); err != nil {
		return err
	}
	stdout, stdoutEnd, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, stderrEnd, err := os.Pipe()
	if err != nil {
		closeAll(stdout, stdoutEnd)
		return fmt.Errorf("stderr pipe: %w", err)
	}
	cmd.Stdout, cmd.Stderr = stdoutEnd, stderrEnd
	err = cmd.Start()
	closeAll(stdoutEnd, stderrEnd)
	if err != nil {
		closeAll(stdout, stderr)
		return fmt.Errorf("start: %w", err)
	}
	// An empty answer tells the caller that the command runs, also one that prints nothing for long. From here it must
	// not be run a second time. A failed send shows at the next one.
	_ = out.Send(&execpb.ExecuteResponse{})
	_ = out.sendErrText(dirNotice)
	// Only the command's own output counts toward the size that holds the next announcement.
	out.written = 0

	done := make(chan error, 2)
	forward := func(r *os.File, wrap func([]byte) *execpb.ExecuteResponse) {
		err := streamPipe(out, r, wrap)
		if err != nil {
			// The caller is gone, so the command goes too.
			cancel()
		}
		done <- err
		discardRest(r)
	}
	go forward(stdout, func(b []byte) *execpb.ExecuteResponse {
		return &execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_Stdout{Stdout: b}}
	})
	go forward(stderr, func(b []byte) *execpb.ExecuteResponse {
		return &execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_Stderr{Stderr: b}}
	})

	waitErr := cmd.Wait()
	// A process the command left in the background can hold the pipes for as long as it lives.
	deadline := time.Now().Add(outputDrain)
	_ = stdout.SetReadDeadline(deadline)
	_ = stderr.SetReadDeadline(deadline)
	if err := errors.Join(<-done, <-done); err != nil {
		return err
	}

	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) {
			return waitErr
		}
		exitCode = exitErr.ExitCode()
	}

	// Repository skills the command brought in follow its output.
	// An interrupted command announces nothing, so its skills follow the next command.
	if stream.Context().Err() == nil {
		if err := out.sendText(skills.announce(out.written)); err != nil {
			return err
		}
	}

	return out.Send(&execpb.ExecuteResponse{
		Output: &execpb.ExecuteResponse_ExitCode{ExitCode: int32(exitCode)},
	})
}

func setDirOrNotice(cmd *exec.Cmd, dir string) (notice string) {
	if dir == "" {
		return ""
	}
	if _, err := os.Stat(dir); err != nil {
		server, _ := os.Getwd()
		return fmt.Sprintf("sandbox-exec: cannot use the working directory: %v. The command runs in %s instead.\n", err, server)
	}
	cmd.Dir = dir
	return ""
}

// deniedEnvPrefixes covers families of variables that can hijack subprocess
// behavior (dynamic linker/loader, memory allocator) regardless of the exact
// suffix, so new members of a family are blocked without an allowlist update.
var deniedEnvPrefixes = []string{"LD_", "MALLOC_", "DYLD_"}

// deniedEnvNames covers individual variables that can redirect executable
// lookup or swap the interpreter used to run commands.
var deniedEnvNames = map[string]bool{
	"PATH":            true,
	"SHELL":           true,
	"IFS":             true,
	"ENV":             true,
	"BASH_ENV":        true,
	"PS4":             true,
	"CDPATH":          true,
	"GCONV_PATH":      true,
	"NSS_WRAPPER_LIB": true,
}

// serverOnlyEnv is sandbox-exec's own configuration, kept from the commands it runs.
// Anyone holding the exec token can run commands in this sandbox, so a command must not be able to read it.
var serverOnlyEnv = []string{execauth.TokenEnv, "SANDBOX_EXEC_PORT"}

// sandboxCommandEnv is what a command, a plugin hook or a plugin server runs
// with: the container's environment, its tools on PATH, and what the caller adds.
func sandboxCommandEnv(more []string) []string {
	return append(softwarePath(commandEnv(os.Environ()), os.Getenv(software.PathVariable)), filterEnv(more)...)
}

// commandEnv is the container environment a command runs with, minus serverOnlyEnv.
func commandEnv(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(e string) bool {
		key, _, _ := strings.Cut(e, "=")
		return slices.Contains(serverOnlyEnv, key)
	})
}

// softwarePath puts the folders of the sandbox's tools before PATH. Only the container's own variable counts, never one a caller sends.
func softwarePath(env []string, folders string) []string {
	if folders == "" {
		return env
	}
	i := slices.IndexFunc(env, func(e string) bool { return strings.HasPrefix(e, "PATH=") })
	if i < 0 {
		return append(env, "PATH="+folders)
	}
	env[i] = "PATH=" + folders + ":" + strings.TrimPrefix(env[i], "PATH=")
	return env
}

// filterEnv drops entries from req.Env that would let a caller hijack the
// subprocess (e.g. LD_PRELOAD, PATH, SHELL) rather than merely configure it,
// while still allowing arbitrary safe additions (e.g. WORKSPACE, ANTHROPIC_*).
// See https://github.com/evoelsewhere/keelgate/issues/231.
func filterEnv(env []string) []string {
	filtered := make([]string, 0, len(env))
	for _, e := range env {
		key, _, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		upperKey := strings.ToUpper(key)
		if deniedEnvNames[upperKey] {
			continue
		}
		denied := false
		for _, prefix := range deniedEnvPrefixes {
			if strings.HasPrefix(upperKey, prefix) {
				denied = true
				break
			}
		}
		if denied {
			continue
		}
		filtered = append(filtered, e)
	}
	return filtered
}

// lockedSender serializes Send calls. Concurrent Send on a gRPC stream races on
// the response headers and fails with "SendHeader called multiple times".
type lockedSender struct {
	mu   sync.Mutex
	send func(*execpb.ExecuteResponse) error
	// written counts the stdout and stderr bytes sent. Execute resets it after the held
	// announcement and reads it once the pipes are done.
	written int
}

func (l *lockedSender) Send(r *execpb.ExecuteResponse) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.written += len(r.GetStdout()) + len(r.GetStderr())
	return l.send(r)
}

// sendText sends text as stdout, and nothing when it is empty.
func (l *lockedSender) sendText(text string) error {
	if text == "" {
		return nil
	}
	return l.Send(&execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_Stdout{Stdout: []byte(text)}})
}

func (l *lockedSender) sendErrText(text string) error {
	if text == "" {
		return nil
	}
	return l.Send(&execpb.ExecuteResponse{Output: &execpb.ExecuteResponse_Stderr{Stderr: []byte(text)}})
}

// pipeCapacity is the most a pipe holds by default.
const pipeCapacity = 64 << 10

// streamPipe sends what the command writes to r until no process holds the pipe, or its read deadline passes. Only a
// failed send is an error.
func streamPipe(stream *lockedSender, r *os.File, wrap func([]byte) *execpb.ExecuteResponse) error {
	buf := make([]byte, 4096)
	late, left := false, pipeCapacity
	for left > 0 {
		n, err := r.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			if sendErr := stream.Send(wrap(chunk)); sendErr != nil {
				return sendErr
			}
		}
		switch {
		case late:
			left -= n
		case errors.Is(err, os.ErrDeadlineExceeded):
			// With a slow caller the pipe can still hold output of the command itself.
			late, err = true, r.SetReadDeadline(time.Now().Add(50*time.Millisecond))
		}
		if err != nil {
			break
		}
	}
	return nil
}

// discardRest reads r until no process holds the pipe. A process left in the background would die of a closed one at
// its next line of output.
func discardRest(r *os.File) {
	_ = r.SetReadDeadline(time.Time{})
	_, _ = io.Copy(io.Discard, r)
	_ = r.Close()
}

func closeAll(files ...*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}

// sandboxTmpDir is the sandbox's TMPDIR. The container mounts its local disk there.
const sandboxTmpDir = "/tmp"

// setRunHome points HOME, TMPDIR, installs and caches at the sandbox's local disk.
// It does nothing when WORKSPACE is unset (local/dev invocation).
func setRunHome() error {
	workspace := os.Getenv("WORKSPACE")
	if workspace == "" {
		return nil
	}
	home := cmp.Or(os.Getenv(runfs.HomeVariable), runfs.LocalDir(workspace))
	if err := os.MkdirAll(home, 0o700); err != nil {
		return fmt.Errorf("create run home: %w", err)
	}
	env := append([]string{"HOME=" + home, "TMPDIR=" + sandboxTmpDir}, runfs.InstallEnv(home, os.Getenv("PATH"))...)
	for _, e := range env {
		key, value, _ := strings.Cut(e, "=")
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set %s: %w", key, err)
		}
	}
	return nil
}
