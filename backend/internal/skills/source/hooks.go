package source

import (
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

// maxCommandBytes is the longest command of a hook or server. A longer one is
// not cut, because half a command does something else.
const maxCommandBytes = 8000

func tooLong(command string, args []string) bool {
	return len(args) > maxListed || len(command)+len(strings.Join(args, " ")) > maxCommandBytes
}

// hooks reads the hook files and the inline hooks of a plugin.
func (r *componentReader) hooks() {
	for _, v := range r.values("hooks") {
		switch v := v.(type) {
		case string:
			if p, ok := r.declaredPath(skillsclient.KindHook, v); ok {
				r.hookFile(p)
			}
		case map[string]any:
			r.hookDoc(v, r.man.Path)
		}
	}
	if !r.defaults("hooks") {
		return
	}
	for _, p := range r.paths {
		composed := strings.HasPrefix(p, copilotDir+"/hooks/") && strings.HasSuffix(p, "/hooks.json")
		if p == "hooks/hooks.json" || p == "hooks.json" || composed {
			r.hookFile(p)
		}
	}
}

func (r *componentReader) hookFile(p string) {
	if r.seen(skillsclient.KindHook, p) {
		return
	}
	doc, ok := r.jsonFile(skillsclient.KindHook, p)
	if !ok {
		return
	}
	object, ok := doc.(map[string]any)
	if !ok {
		r.problem(skillsclient.KindHook, path.Base(p), p, p+" lists no hooks.")
		return
	}
	r.hookDoc(object, p)
}

// hookDoc reads {"hooks": {Event: [...]}} or the map of events itself.
func (r *componentReader) hookDoc(doc map[string]any, file string) {
	r.mods(doc["modules"], file)
	events, ok := doc["hooks"].(map[string]any)
	if !ok {
		events = doc
	}
	for _, event := range slices.Sorted(maps.Keys(events)) {
		if event == "modules" {
			continue
		}
		items, _ := events[event].([]any)
		for _, item := range items {
			group, ok := item.(map[string]any)
			if !ok {
				continue
			}
			handlers, wrapped := group["hooks"].([]any)
			if !wrapped {
				handlers = []any{group}
			}
			for _, h := range handlers {
				if handler, ok := h.(map[string]any); ok {
					r.hook(event, text(group["matcher"]), handler, wrapped, file)
				}
			}
		}
	}
}

// mods are hooks written in JavaScript, which run inside the harness.
func (r *componentReader) mods(v any, file string) {
	if v == nil {
		return
	}
	modules := textList(v)
	if len(modules) == 0 {
		modules = []string{"modules"}
	}
	for _, m := range modules[:min(len(modules), maxListed)] {
		at := file
		for _, p := range []string{path.Join(path.Dir(file), m), path.Clean(m)} {
			if _, ok := r.t[p]; ok {
				at = p
				break
			}
		}
		name := stemOf(path.Base(m), ".mjs", ".cjs", ".js", ".ts")
		r.add(Component{Kind: skillsclient.KindMod, Name: name, File: at, Description: "JavaScript that runs inside the harness."})
	}
}

// hookFormat is the tool whose event names and payload a handler expects. The
// grouped form is that of Claude Code and Codex, the flat one that of the rest.
func (r *componentReader) hookFormat(event string, wrapped bool) Format {
	camel := event != "" && unicode.IsLower(rune(event[0]))
	switch {
	case wrapped && !camel && r.format == FormatCodex:
		return FormatCodex
	case wrapped && !camel:
		return FormatClaude
	case r.format == FormatCursor || r.format == FormatCopilot:
		return r.format
	case camel:
		return FormatCopilot
	}
	return FormatGeneric
}

// hookDescription says what a handler without a command does.
func hookDescription(h map[string]any) string {
	if url := text(h["url"]); url != "" {
		return safeAddress(url)
	}
	if tool := text(h["tool"]); tool != "" {
		return strings.TrimPrefix(text(h["server"])+" "+tool, " ")
	}
	return scrubText(firstLine([]byte(firstText(h["statusMessage"], h["prompt"]))))
}

func (r *componentReader) hook(event, matcher string, h map[string]any, wrapped bool, file string) {
	part := &HookPart{
		Event: clip(event, maxPluginName), Matcher: clip(matcher, maxPluginDescription),
		Type: clip(firstText(h["type"], "command"), maxPluginName), Command: scrubText(firstText(h["command"], h["bash"], h["exec"])),
		Args: scrubArgs(textList(h["args"])), If: clip(text(h["if"]), maxPluginDescription),
		Async: h["async"] == true, Format: string(r.hookFormat(event, wrapped)),
	}
	for _, key := range []string{"timeout", "timeoutSec", "timeoutSecs"} {
		if secs, ok := h[key].(float64); ok && secs > 0 && part.TimeoutSecs == 0 {
			part.TimeoutSecs = int(min(secs, 86400))
		}
	}
	// The same hook in two files of a plugin is one hook.
	same, err := json.Marshal(part)
	if err != nil || r.hookSeen[string(same)] {
		return
	}
	r.hookSeen[string(same)] = true

	name := safeName(part.Event)
	r.hookCount[name]++
	c := Component{
		Kind: skillsclient.KindHook, Name: name + "-" + strconv.Itoa(r.hookCount[name]), File: file, Hook: part,
		Description: hookDescription(h), Options: r.usedBy(h),
	}
	switch {
	case tooLong(part.Command, part.Args):
		part.Command, part.Args, c.Problem = "", nil, "Its command is over the size limit."
	case part.Type == "command" && part.Command == "" && text(h["powershell"]) != "":
		c.Problem = "It has only a PowerShell command."
	case part.Type == "command" && part.Command == "":
		c.Problem = "It has no command."
	}
	r.add(c)
}
