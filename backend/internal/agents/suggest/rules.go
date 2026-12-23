package suggest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// The keys of the sandbox images a suggestion names, as templates name them.
const (
	imageBase   = "base"
	imageGo     = "go"
	imageNode   = "node"
	imagePython = "python"
)

// The versions the sandbox images hold, which need no tool.
const (
	imageNodeMajor  = 24
	imagePythonText = "3.13"
)

// Input is what a suggestion is made from.
type Input struct {
	Files []File
	// Catalog holds the software that may be suggested, the services of the team included.
	Catalog software.Catalog
	// Disabled are the entries the administrator turned off.
	Disabled []string
	// ImageName is the name of the sandbox image of a key: base, go, node or python.
	ImageName func(key string) string
}

// analysis collects what the files ask for.
type analysis struct {
	in    Input
	files map[string]string
	out   Result
	// picked are the entries of the software, by name.
	picked map[string]bool
	// languages are the image keys the files ask for, with the file that says so.
	languages map[string]Choice
	// heavy is why the work needs a large sandbox, empty when nothing does.
	heavy Choice
	// cpus and memory are what a devcontainer asks of its host.
	cpus   int
	memory int64
	host   string
}

// Analyze says what the files ask for.
func Analyze(in Input) Result {
	files, skipped := sortedFiles(in.Files)
	a := &analysis{
		in: in, files: files, picked: map[string]bool{}, languages: map[string]Choice{},
		out: Result{Software: []Choice{}, Missing: []Note{}, Hints: skipped, Files: []string{}},
	}
	for _, name := range sortedKeys(files) {
		a.out.Files = append(a.out.Files, Clean(name))
	}
	// Compose names the servers, so it goes before the drivers in the dependencies.
	a.compose()
	a.devcontainer()
	a.goModule()
	a.node()
	a.python()
	a.jvm()
	a.rust()
	a.dotnet()
	a.php()
	a.ruby()
	a.image()
	a.size()
	a.template()
	if len(files) == 0 {
		a.hint("", "None of the files that say what a project needs was found.")
	}
	if a.out.Hints == nil {
		a.out.Hints = []Note{}
	}
	return a.out
}

func (a *analysis) hint(file, format string, args ...any) {
	n := Note{Text: fmt.Sprintf(format, args...), File: Clean(file)}
	if len(a.out.Hints) < maxNotes && !slices.Contains(a.out.Hints, n) {
		a.out.Hints = append(a.out.Hints, n)
	}
}

func (a *analysis) missing(file, name, reason string) {
	n := Note{Name: Clean(name), Text: reason, File: Clean(file)}
	if n.Name != "" && len(a.out.Missing) < maxNotes && !slices.ContainsFunc(a.out.Missing, func(m Note) bool { return m.Name == n.Name }) {
		a.out.Missing = append(a.out.Missing, n)
	}
}

// add suggests an entry of the catalog, once. version is what the project asks for, "" for the default; a version
// the catalog does not have gives the default and a hint.
func (a *analysis) add(name, version, file, reason string) {
	if a.picked[name] {
		return
	}
	e, ok := a.in.Catalog.Entry(name)
	switch {
	case !ok:
		a.missing(file, name, "The catalog does not have it.")
		return
	case slices.Contains(a.in.Disabled, name):
		a.missing(file, e.Label, "An administrator turned it off.")
		return
	}
	chosen := e.Default
	if version != "" {
		if _, has := e.Version(version); has {
			chosen = version
		} else {
			a.hint(file, "The project asks for %s %s. The catalog has %s.", e.Label, Clean(version), e.Default)
		}
	}
	a.picked[name] = true
	a.out.Software = append(a.out.Software, Choice{Name: name, Label: e.Label, Version: chosen, Reason: reason, File: Clean(file)})
}

// language notes that the project is written in the language of an image.
func (a *analysis) language(key, file, reason string) {
	if _, ok := a.languages[key]; !ok {
		a.languages[key] = Choice{Reason: reason, File: Clean(file)}
	}
}

func (a *analysis) needsRoom(file, reason string) {
	if a.heavy.Reason == "" {
		a.heavy = Choice{Reason: reason, File: Clean(file)}
	}
}

// image picks the sandbox image of the main language and adds the others as tools.
func (a *analysis) image() {
	key := imageBase
	why := Choice{Reason: "No language of a bundled image was found."}
	for _, k := range []string{imageGo, imageNode, imagePython} {
		if c, ok := a.languages[k]; ok {
			key, why = k, c
			break
		}
	}
	why.Name = a.in.ImageName(key)
	a.out.SandboxImage = &why
	if c, ok := a.languages[imageNode]; ok && key != imageNode {
		a.add("node", "", c.File, "The image has no Node.js.")
	}
}

// presets are the sizes of an environment with their CPUs and memory, smallest first.
var presets = []struct {
	name   string
	cpus   int
	memory int64
}{{"small", 1, 2 << 30}, {"medium", 2, 4 << 30}, {"large", 4, 8 << 30}, {"x-large", 8, 16 << 30}}

func (a *analysis) size() {
	at, why := 1, Choice{Reason: "Enough for most projects."}
	if a.heavy.Reason != "" {
		at, why = 2, a.heavy
	}
	if a.cpus > 0 || a.memory > 0 {
		at = slices.IndexFunc(presets, func(p struct {
			name   string
			cpus   int
			memory int64
		}) bool {
			return p.cpus >= a.cpus && p.memory >= a.memory
		})
		why = Choice{Reason: "The devcontainer asks for this much of its host.", File: a.host}
		if at < 0 {
			at = len(presets) - 1
			why.Reason = "The devcontainer asks for more than the largest preset."
		}
	}
	why.Name = presets[at].name
	a.out.Size = &why
}

// template names the template that fits the image and most of the software.
func (a *analysis) template() {
	key := imageBase
	for _, k := range []string{imageGo, imageNode, imagePython} {
		if _, ok := a.languages[k]; ok {
			key = k
			break
		}
	}
	best, most := Choice{}, 0
	for _, t := range a.in.Catalog.Templates() {
		if t.Image != key || len(t.Software) <= most {
			continue
		}
		if slices.ContainsFunc(t.Software, func(s software.Selection) bool { return !a.picked[s.Name] }) {
			continue
		}
		best, most = Choice{Name: t.Name, Label: t.Label, Reason: "It holds this image and software of this project."}, len(t.Software)
	}
	if most > 0 {
		a.out.Template = &best
	}
}

// object reads a JSON file, which may hold comments and trailing commas. A field of another type than expected is
// left empty.
func (a *analysis) object(file string) map[string]json.RawMessage {
	content, ok := a.files[file]
	if !ok {
		return nil
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal([]byte(relaxed(content)), &out); err != nil {
		a.hint(file, "Not understood: it is not valid JSON.")
	}
	return out
}

func stringOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

func objectOf(raw json.RawMessage) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

// relaxed removes the comments and trailing commas of JSON with comments.
func relaxed(s string) string {
	// comma is where the last comma was written while only space and comments followed it, -1 otherwise.
	comma := -1
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if end, blank, ok := comment(s, i); ok {
			out = append(out, blank)
			i = end
			continue
		}
		c := s[i]
		switch c {
		case '"':
			end := stringEnd(s, i)
			out = append(out, s[i:end]...)
			i, comma = end-1, -1
			continue
		case ',':
			comma = len(out)
		case '}', ']':
			if comma >= 0 {
				out[comma] = ' '
			}
			comma = -1
		case ' ', '\t', '\n', '\r':
		default:
			comma = -1
		}
		out = append(out, c)
	}
	return string(out)
}

// stringEnd is the index after the string that starts at i, or the end of s when it does not close.
func stringEnd(s string, i int) int {
	for i++; i < len(s) && s[i] != '"'; i++ {
		if s[i] == '\\' {
			i++
		}
	}
	return min(i+1, len(s))
}

// comment reports a comment that starts at i, with the index of its last byte and the space that takes its place.
func comment(s string, i int) (last int, blank byte, ok bool) {
	switch {
	case strings.HasPrefix(s[i:], "//"):
		if n := strings.IndexByte(s[i:], '\n'); n >= 0 {
			return i + n, '\n', true
		}
		return len(s), '\n', true
	case strings.HasPrefix(s[i:], "/*"):
		if n := strings.Index(s[i+2:], "*/"); n >= 0 {
			return i + n + 3, ' ', true
		}
		return len(s), ' ', true
	}
	return 0, 0, false
}
