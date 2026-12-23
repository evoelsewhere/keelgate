package main

// `keelgate-runtime-mcp plugin-server <name>` stands in for a plugin's local MCP
// server (docs/adr/2026-12-23-catalogs-skills-and-plugins.md, section 8). The
// program runs in the run's sandbox, started on first use. Two fixed tools work
// also in a harness that reads the tool list once, before there is a sandbox.
// It never provisions a sandbox and runs nothing here.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/execclient"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/pluginfile"
)

const (
	pluginServerArg = "plugin-server"

	// pluginStartTimeout covers a program that downloads itself first.
	pluginStartTimeout = 120 * time.Second
	pluginCallTimeout  = 600 * time.Second

	maxMessageBytes = 8 << 20
	maxToolList     = 200 << 10
	stderrTail      = 4 << 10
)

var (
	errNoSandboxForServer = errors.New("this run has no sandbox, and the server runs in one. Call the provision_sandbox tool, then try again")
	errUnknownServer      = errors.New("the run has no such plugin server")
)

// pluginServer relays to one program. mu guards the program.
type pluginServer struct {
	workspace, name string

	mu      sync.Mutex
	program *program
}

// program is the server running in the sandbox.
type program struct {
	sandbox execclient.Sandbox
	process *execclient.Process

	send sync.Mutex // one message at a time on the program's input

	mu      sync.Mutex
	nextID  int
	waiting map[int]chan rpcReply
	stderr  []byte
	gone    error // why the program ended, set once done is closed
	done    chan struct{}
}

type rpcReply struct {
	result json.RawMessage
	err    error
}

// servePluginServer answers the harness on r and w.
func servePluginServer(workspace, name string, r io.Reader, w io.Writer) error {
	s := &pluginServer{workspace: workspace, name: name}
	defer s.stop(nil)
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxMessageBytes)
	var out sync.Mutex
	enc := json.NewEncoder(w)
	reply := func(resp jsonRPCResponse) {
		out.Lock()
		defer out.Unlock()
		_ = enc.Encode(resp)
	}
	var calls sync.WaitGroup
	defer calls.Wait()
	for scanner.Scan() {
		var req jsonRPCRequest
		// A notification has no id and gets no response.
		if json.Unmarshal(scanner.Bytes(), &req) != nil || req.ID == nil {
			continue
		}
		if req.Method == "tools/call" {
			// A long call must not hold back a ping.
			calls.Go(func() { reply(s.handle(req)) })
			continue
		}
		reply(s.handle(req))
	}
	return scanner.Err()
}

func (s *pluginServer) handle(req jsonRPCRequest) jsonRPCResponse {
	ok := func(result any) jsonRPCResponse { return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: result} }
	switch req.Method {
	case "initialize":
		return ok(map[string]any{
			"protocolVersion": "2024-11-05",
			"serverInfo":      map[string]any{"name": s.name, "version": "1.0.0"},
			"capabilities":    map[string]any{"tools": map[string]any{}},
		})
	case "ping":
		return ok(map[string]any{})
	case "resources/list", "resources/templates/list":
		return ok(map[string]any{"resources": []any{}, "resourceTemplates": []any{}})
	case "tools/list":
		return ok(map[string]any{"tools": s.tools()})
	case "tools/call":
		var params struct {
			Name      string `json:"name"`
			Arguments struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			} `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return errResponse(req.ID, -32602, "invalid params")
		}
		var result any
		var err error
		switch params.Name {
		case "list_tools":
			result, err = s.listTools()
		case "call_tool":
			result, err = s.callTool(params.Arguments.Name, params.Arguments.Arguments)
		default:
			return errResponse(req.ID, -32601, "unknown tool: "+params.Name)
		}
		if err != nil {
			return ok(map[string]any{"content": textContent(err.Error()), "isError": true})
		}
		return ok(result)
	default:
		return errResponse(req.ID, -32601, "method not found")
	}
}

func textContent(text string) []map[string]any {
	return []map[string]any{{"type": "text", "text": text}}
}

func (s *pluginServer) tools() []map[string]any {
	return []map[string]any{
		{
			"name":        "list_tools",
			"description": "Lists the tools of the " + s.name + " server, with the input schema of each. The server starts in the sandbox, so provision one first.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "call_tool",
			"description": "Calls a tool of the " + s.name + " server. Use list_tools for the names and input schemas.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
				"name":      map[string]any{"type": "string", "description": "A tool name from list_tools."},
				"arguments": map[string]any{"type": "object", "description": "The tool's arguments, as its input schema says."},
			}, "required": []string{"name"}},
		},
	}
}

func (s *pluginServer) listTools() (any, error) {
	var tools []json.RawMessage
	cursor := ""
	// A bound on the pages keeps a server that repeats its cursor from looping.
	for range 20 {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := s.request("tools/list", params, true)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools      []json.RawMessage `json:"tools"`
			NextCursor string            `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("the server's tool list could not be read: %w", err)
		}
		tools = append(tools, page.Tools...)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	data, err := json.Marshal(map[string]any{"tools": tools})
	if err != nil {
		return nil, fmt.Errorf("encode tools: %w", err)
	}
	if len(data) > maxToolList {
		data = append(data[:maxToolList], "... (cut: the list is too long)"...)
	}
	return map[string]any{"content": textContent(string(data))}, nil
}

func (s *pluginServer) callTool(name string, arguments json.RawMessage) (any, error) {
	if name == "" {
		return nil, errors.New("name is required: a tool name from list_tools")
	}
	if len(arguments) == 0 || string(arguments) == "null" {
		arguments = json.RawMessage("{}")
	}
	raw, err := s.request("tools/call", map[string]any{"name": name, "arguments": arguments}, false)
	if err != nil {
		return nil, err
	}
	// The program's own result, its content and its error flag, is the answer.
	return raw, nil
}

// request sends one request to the program, starting it first when it does not
// run. A request that changes nothing is sent once more after a lost program.
func (s *pluginServer) request(method string, params any, repeatable bool) (json.RawMessage, error) {
	p, err := s.running()
	if err != nil {
		return nil, err
	}
	result, err := p.call(method, params, pluginCallTimeout)
	var lost *lostError
	if errors.As(err, &lost) {
		s.stop(p)
		if repeatable {
			if p, err = s.running(); err != nil {
				return nil, err
			}
			return p.call(method, params, pluginCallTimeout)
		}
	}
	return result, err
}

// running is the program in the run's sandbox. A replaced sandbox gets a new one.
func (s *pluginServer) running() (*program, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sb, ok, err := execclient.Find(context.Background(), s.workspace)
	if err != nil {
		return nil, fmt.Errorf("the run's sandbox could not be found: %w", err)
	}
	if !ok {
		return nil, errNoSandboxForServer
	}
	if p := s.program; p != nil {
		select {
		case <-p.done:
		default:
			if p.sandbox == sb {
				return p, nil
			}
		}
		p.process.Close()
		s.program = nil
	}
	p, err := startProgram(s.workspace, s.name, sb)
	if err != nil {
		return nil, err
	}
	s.program = p
	return p, nil
}

// stop ends p, or whatever runs when p is nil.
func (s *pluginServer) stop(p *program) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.program != nil && (p == nil || s.program == p) {
		s.program.process.Close()
		s.program = nil
	}
}

// pluginCommand is the shell command that starts server. The sandbox's shell
// fills ${NAME} from its own environment, and no value can end its word.
func pluginCommand(workspace string, server pluginfile.Server) string {
	var b strings.Builder
	b.WriteString(`mkdir -p "$CLAUDE_PLUGIN_DATA" 2>/dev/null` + "\n")
	for _, v := range server.Env {
		switch {
		case !isEnvName(v.Name):
		case v.Variable == "":
			b.WriteString("export " + v.Name + "=" + pluginfile.Word(v.Value, nil) + "\n")
		case isEnvName(v.Variable):
			b.WriteString(`if [ -n "${` + v.Variable + `+set}" ]; then export ` + v.Name + `="$` + v.Variable + `"; fi` + "\n")
		}
	}
	dir := workspace
	if server.Cwd != "" {
		dir = server.Cwd
		if !path.IsAbs(dir) && !strings.HasPrefix(dir, "${") {
			dir = path.Join(server.Root, dir)
		}
	}
	b.WriteString("cd " + pluginfile.Word(dir, nil) + " || exit 1\nexec " + pluginfile.Word(server.Command, nil))
	for _, a := range server.Args {
		b.WriteString(" " + pluginfile.Word(a, nil))
	}
	return b.String()
}

func isEnvName(s string) bool {
	for i, r := range s {
		if r != '_' && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return s != ""
}

// startProgram starts the server in sb and does the MCP handshake with it.
func startProgram(workspace, name string, sb execclient.Sandbox) (*program, error) {
	file, err := pluginfile.Load(workspace)
	if err != nil {
		return nil, fmt.Errorf("read the run's plugin servers: %w", err)
	}
	var server *pluginfile.Server
	for i := range file.Servers {
		if file.Servers[i].Name == name {
			server = &file.Servers[i]
		}
	}
	if server == nil {
		return nil, errUnknownServer
	}
	process, err := execclient.Attach(context.Background(), sb, execclient.Command{
		Command: pluginCommand(workspace, *server), WorkingDir: workspace,
		Env: pluginfile.Env(workspace, server.Plugin, server.Root),
	})
	if err != nil {
		return nil, &lostError{err.Error()}
	}
	p := &program{sandbox: sb, process: process, waiting: map[int]chan rpcReply{}, done: make(chan struct{})}
	go p.read()
	if _, err := p.call("initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "keelgate-runtime-mcp", "version": "1.0.0"},
	}, pluginStartTimeout); err != nil {
		process.Close()
		return nil, fmt.Errorf("the server did not start: %w", err)
	}
	if err := p.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		process.Close()
		return nil, err
	}
	return p, nil
}

// lostError is a program that ended or a sandbox that went away.
type lostError struct{ reason string }

func (e *lostError) Error() string { return e.reason }

// read hands each answer of the program to its call, until the program ends.
func (p *program) read() {
	var line []byte
	reason := "the server stopped"
	for {
		out, err := p.process.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			reason = "the sandbox was lost: " + err.Error()
			break
		}
		if out.Exit != nil {
			reason = fmt.Sprintf("the server exited with code %d", *out.Exit)
		}
		p.mu.Lock()
		p.stderr = append(p.stderr, out.Stderr...)
		p.stderr = p.stderr[max(0, len(p.stderr)-stderrTail):]
		p.mu.Unlock()
		line = append(line, out.Stdout...)
		for {
			i := bytes.IndexByte(line, '\n')
			if i < 0 {
				break
			}
			p.receive(line[:i])
			line = line[i+1:]
		}
		if len(line) > maxMessageBytes {
			reason = "the server sent a message that is too long"
			break
		}
	}
	p.mu.Lock()
	if tail := strings.TrimSpace(string(p.stderr)); tail != "" {
		reason += "\n" + tail
	}
	p.gone = &lostError{reason}
	p.mu.Unlock()
	close(p.done)
}

// receive reads one line of the program. A line that is no JSON-RPC message is
// noise the program printed.
func (p *program) receive(line []byte) {
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if json.Unmarshal(line, &msg) != nil || len(msg.ID) == 0 {
		return
	}
	if msg.Method != "" {
		// A request of the server: it may ping, and this client offers nothing else.
		answer := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
		if msg.Method == "ping" {
			answer["result"] = map[string]any{}
		} else {
			answer["error"] = rpcError{Code: -32601, Message: "method not found"}
		}
		go func() { _ = p.write(answer) }()
		return
	}
	var id int
	if json.Unmarshal(msg.ID, &id) != nil {
		return
	}
	p.mu.Lock()
	ch := p.waiting[id]
	delete(p.waiting, id)
	p.mu.Unlock()
	if ch == nil {
		return
	}
	if msg.Error != nil {
		ch <- rpcReply{err: fmt.Errorf("the server answered with error %d: %s", msg.Error.Code, msg.Error.Message)}
		return
	}
	ch <- rpcReply{result: msg.Result}
}

func (p *program) write(message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("encode message: %w", err)
	}
	p.send.Lock()
	defer p.send.Unlock()
	if _, err := p.process.Write(append(data, '\n')); err != nil {
		return &lostError{"the sandbox was lost: " + err.Error()}
	}
	return nil
}

func (p *program) call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	ch := make(chan rpcReply, 1)
	p.mu.Lock()
	p.nextID++
	id := p.nextID
	p.waiting[id] = ch
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.waiting, id)
		p.mu.Unlock()
	}()
	// A failed send shows as the end of the program, with its own words.
	sent := p.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.result, r.err
	case <-p.done:
		select {
		case r := <-ch:
			return r.result, r.err
		default:
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		return nil, p.gone
	case <-timer.C:
		if sent != nil {
			return nil, sent
		}
		return nil, fmt.Errorf("the server did not answer %s within %s", method, timeout)
	}
}

// runPluginServer is the plugin-server command.
func runPluginServer(name string) error {
	return servePluginServer(os.Getenv("WORKSPACE"), name, os.Stdin, os.Stdout)
}
