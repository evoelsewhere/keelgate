package repoimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// Source is what a commit holds: keelgate.yml, and the files it names by path.
type Source struct {
	raw   []byte
	file  File
	files map[string][]byte
}

// ReadSource reads the commit. The archive is read twice, since keelgate.yml may come after the files it names.
func ReadSource(open Open) (*Source, error) {
	raw, err := readFile(open)
	if err != nil {
		return nil, err
	}
	file, err := parseFile(raw)
	if err != nil {
		return nil, err
	}
	files, err := readResources(open, file.Resources)
	if err != nil {
		return nil, err
	}
	return &Source{raw: raw, file: file, files: files}, nil
}

// Bundle checks the resources of the commit for the tenant.
func (s *Source) Bundle(tenant string) (*Bundle, error) { return parse(s.raw, s.file, s.files, tenant) }

// ErrNoResource is an item that the commit does not hold.
var ErrNoResource = errors.New("the repository no longer holds this")

// GenerationOf changes when the resource of the item does, or is ErrNoResource.
func (s *Source) GenerationOf(kind, name string) (int64, error) {
	b, err := s.Bundle("")
	if err != nil {
		return 0, err
	}
	for _, item := range b.Items {
		if item.Kind == kind && item.Resource.Name == name {
			return item.Resource.Generation(), nil
		}
	}
	return 0, ErrNoResource
}

// document is one of a file. root is its mapping, and spec what stands under its key spec.
type document struct {
	path       string
	all        []*yaml.Node
	index      int
	root, spec *yaml.Node
}

func (s *Source) find(kind, name string) (*document, error) {
	i := kindAt(kind)
	if i < 0 {
		return nil, ErrNoResource
	}
	missing := ErrNoResource
	for _, path := range slices.Sorted(maps.Keys(s.files)) {
		dec := yaml.NewDecoder(bytes.NewReader(s.files[path]))
		doc := document{path: path, index: -1}
		for {
			var node yaml.Node
			err := dec.Decode(&node)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				// An import reads such a file with another parser, so the item may be here.
				missing = ErrNotWritten
				break
			}
			doc.all = append(doc.all, &node)
			if len(node.Content) == 0 {
				continue
			}
			root := node.Content[0]
			if scalarAt(root, "kind") == kinds[i].manifest && scalarAt(valueAt(root, "metadata"), "name") == name {
				doc.index, doc.root, doc.spec = len(doc.all)-1, root, valueAt(root, "spec")
			}
		}
		if doc.index >= 0 && doc.spec != nil {
			return &doc, nil
		}
	}
	return nil, missing
}

func kindAt(declared string) int {
	return slices.IndexFunc(kinds, func(k struct{ manifest, declared string }) bool { return k.declared == declared })
}

func valueAt(m *yaml.Node, key string) *yaml.Node {
	if i := keyAt(m, key); i >= 0 {
		return m.Content[i+1]
	}
	return nil
}

func keyAt(m *yaml.Node, key string) int {
	if m == nil || m.Kind != yaml.MappingNode {
		return -1
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func scalarAt(m *yaml.Node, key string) string {
	if v := valueAt(m, key); v != nil {
		return v.Value
	}
	return ""
}

var (
	// ErrSame is a change that changes nothing in the file.
	ErrSame = errors.New("nothing changes in the repository")
	// ErrNotWritten is a change of a file that is written in a way that Edit does not know.
	ErrNotWritten = errors.New("the file is written in a way that cannot be changed from here. Change it in the repository")
)

// Edit writes what changes from before to after, two specs of the item, into the file that holds it, and returns the path of
// the file and its new content. What the file says besides stays, also when it is not what before says. Only the lines of a
// field that changes are written anew, so comments and the order of the others stay.
func (s *Source) Edit(kind, name string, before, after json.RawMessage) (path string, content []byte, err error) {
	doc, err := s.find(kind, name)
	if err != nil {
		return "", nil, err
	}
	var from, to map[string]any
	if err = errors.Join(json.Unmarshal(before, &from), json.Unmarshal(after, &to)); err != nil {
		return "", nil, fmt.Errorf("read the specs of a change: %w", err)
	}
	held, err := s.specOf(kind, name)
	if err != nil {
		return "", nil, err
	}
	next := merged(withDefaultEnvironment(held, from, to), from, to)
	want, written, err := readAs(kind, next)
	if err != nil {
		return "", nil, err
	}
	if reflect.DeepEqual(want, held) {
		return "", nil, ErrSame
	}
	// The lines first. Where the file is written in another way than usual, the whole document is written anew.
	for _, write := range []func() ([]byte, error){
		func() ([]byte, error) { return spliced(s.files[doc.path], doc.spec, held, next, written) },
		func() ([]byte, error) { return doc.rewritten(held, next, written) },
	} {
		content, err = write()
		if err != nil {
			continue
		}
		edited := &Source{raw: s.raw, file: s.file, files: maps.Clone(s.files)}
		edited.files[doc.path] = content
		var got map[string]any
		if got, err = edited.specOf(kind, name); err == nil && reflect.DeepEqual(got, want) {
			return doc.path, content, nil
		}
		// Any other error is about what was asked for, such as an environment that the repository does not hold.
		if err == nil || errors.Is(err, manifest.ErrSyntax) {
			err = ErrNotWritten
		}
	}
	return "", nil, err
}

// readAs returns what an import reads when a file says spec, with the defaults of its kind, and spec itself as YAML in the usual
// order of its fields.
func readAs(kind string, spec map[string]any) (want map[string]any, written *yaml.Node, err error) {
	ordered, err := typedSpec(kind, spec)
	if err != nil {
		return nil, nil, err
	}
	if written, err = yamlNode(ordered); err != nil {
		return nil, nil, err
	}
	if err = json.Unmarshal(ordered, &want); err != nil {
		return nil, nil, fmt.Errorf("read a spec: %w", err)
	}
	v1.ApplyDefaults(kinds[kindAt(kind)].manifest, want)
	if ordered, err = typedSpec(kind, want); err != nil {
		return nil, nil, err
	}
	want = nil
	if err = json.Unmarshal(ordered, &want); err != nil {
		return nil, nil, fmt.Errorf("read a spec: %w", err)
	}
	return want, written, nil
}

// typedSpec writes the spec as its type does.
func typedSpec(kind string, spec map[string]any) (json.RawMessage, error) {
	var typed any
	switch kind {
	case declarative.KindEnvironments:
		typed = &v1.EnvironmentSpec{}
	case declarative.KindAgents:
		typed = &v1.AgentSpec{}
	case declarative.KindTriggers:
		typed = &v1.TriggerSpec{}
	default:
		return nil, ErrNoResource
	}
	raw, err := json.Marshal(spec)
	if err == nil {
		err = json.Unmarshal(raw, typed)
	}
	if err != nil {
		return nil, fmt.Errorf("read a spec: %w", err)
	}
	return json.Marshal(typed)
}

// specOf is the spec of an item as an import reads it, with the defaults of its kind.
func (s *Source) specOf(kind, name string) (map[string]any, error) {
	b, err := s.Bundle("")
	if err != nil {
		return nil, err
	}
	for _, item := range b.Items {
		if item.Kind == kind && item.Resource.Name == name {
			raw, specErr := item.Resource.SpecJSON()
			if specErr != nil {
				return nil, specErr
			}
			var out map[string]any
			return out, json.Unmarshal(raw, &out)
		}
	}
	return nil, ErrNoResource
}

// withDefaultEnvironment is held where its only environment says that it is the default one, as an agent has it. A file need not
// say that, and has to once a change adds another one.
func withDefaultEnvironment(held, before, after map[string]any) map[string]any {
	const key = "environments"
	list, _ := held[key].([]any)
	if len(list) != 1 || reflect.DeepEqual(before[key], after[key]) {
		return held
	}
	only, ok := list[0].(map[string]any)
	if !ok {
		return held
	}
	only = maps.Clone(only)
	only["default"] = true
	out := maps.Clone(held)
	out[key] = []any{only}
	return out
}

// merged is held with what changes from before to after.
func merged(held, before, after map[string]any) map[string]any {
	out := maps.Clone(held)
	if out == nil {
		out = map[string]any{}
	}
	for _, key := range changedKeys(before, after) {
		next, stays := after[key]
		if stays || isList(out[key]) && isList(before[key]) {
			next = mergedValue(out[key], before[key], next)
		}
		if list, ok := next.([]any); next == nil || ok && len(list) == 0 {
			delete(out, key)
			continue
		}
		out[key] = next
	}
	return out
}

func isList(v any) bool { _, ok := v.([]any); return ok }

// mergedValue is merged for one value. One that is neither a mapping nor a list is that of after.
func mergedValue(held, before, after any) any {
	if reflect.DeepEqual(held, before) {
		return after
	}
	heldMap, isMap := held.(map[string]any)
	fromMap, fromIs := before.(map[string]any)
	toMap, toIs := after.(map[string]any)
	if isMap && fromIs && toIs {
		return merged(heldMap, fromMap, toMap)
	}
	if !isList(held) || !isList(after) && after != nil {
		return after
	}
	heldList, _ := held.([]any)
	from, _ := before.([]any)
	to, _ := after.([]any)
	if out, ok := mergedList(heldList, from, to); ok {
		return out
	}
	return after
}

// mergedList is held with the items that after has and before has not, and without those that went. ok is false for lists whose
// items have nothing to tell them apart by.
func mergedList(held, before, after []any) (out []any, ok bool) {
	h, okHeld := byKey(held)
	b, okBefore := byKey(before)
	a, okAfter := byKey(after)
	if !okHeld || !okBefore || !okAfter {
		return nil, false
	}
	out = []any{}
	for _, item := range held {
		key := keyOf(item)
		was, before := b[key]
		next, stays := a[key]
		switch {
		case stays && !reflect.DeepEqual(was, next):
			out = append(out, mergedValue(item, was, next))
		case stays || !before:
			out = append(out, item)
		}
	}
	for _, item := range after {
		key := keyOf(item)
		// One that went from the file stays away, unless it is what the change is about.
		if _, there := h[key]; !there && !reflect.DeepEqual(b[key], item) {
			out = append(out, item)
		}
	}
	return out, true
}

// listKeys are the fields that tell the items of a list apart, in every list of the kinds that a repository holds.
var listKeys = []string{"name", "server", "connection"}

// keyOf is what tells an item from the others of its list: itself, or one of listKeys. It is nil for one without.
func keyOf(item any) any {
	fields, isMap := item.(map[string]any)
	if !isMap {
		return item
	}
	for _, key := range listKeys {
		if v, ok := fields[key].(string); ok {
			return key + " " + v
		}
	}
	return nil
}

func byKey(list []any) (out map[any]any, ok bool) {
	out = map[any]any{}
	for _, item := range list {
		if isList(item) {
			return nil, false
		}
		key := keyOf(item)
		if _, twice := out[key]; twice || key == nil {
			return nil, false
		}
		out[key] = item
	}
	return out, true
}

func changedKeys(before, after map[string]any) []string {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(before)) {
		if next, stays := after[key]; !stays || !reflect.DeepEqual(before[key], next) {
			out = append(out, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(after)) {
		if _, was := before[key]; !was {
			out = append(out, key)
		}
	}
	return out
}

// rewritten encodes the documents of the file again, with the change in one of them. Comments stay, and blank lines go.
func (d *document) rewritten(before, after map[string]any, written *yaml.Node) ([]byte, error) {
	setNode(d.spec, before, after, written)
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	for _, node := range d.all {
		if len(node.Content) == 0 {
			continue
		}
		if err := enc.Encode(node); err != nil {
			return nil, fmt.Errorf("write YAML: %w", err)
		}
	}
	err := enc.Close()
	return out.Bytes(), err
}

func setNode(m *yaml.Node, before, after map[string]any, written *yaml.Node) {
	for _, key := range changedKeys(before, after) {
		at, next := keyAt(m, key), valueAt(written, key)
		from, fromMap := before[key].(map[string]any)
		to, toMap := after[key].(map[string]any)
		switch {
		case next == nil && at >= 0:
			m.Content = slices.Delete(m.Content, at, at+2)
		case next == nil:
		case at < 0:
			m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, next)
		case fromMap && toMap && m.Content[at+1].Kind == yaml.MappingNode:
			setNode(m.Content[at+1], from, to, next)
		default:
			m.Content[at+1] = next
		}
	}
}

// errOtherStyle is a file whose lines cannot be changed one by one.
var errOtherStyle = errors.New("the resource is not written line by line")

// lineEdit replaces the lines from start to before end.
type lineEdit struct {
	start, end int
	lines      []string
}

// spliced replaces only the lines of the fields that change.
func spliced(content []byte, spec *yaml.Node, before, after map[string]any, written *yaml.Node) ([]byte, error) {
	eol := "\n"
	if bytes.Contains(content, []byte("\r\n")) {
		eol = "\r\n"
	}
	text := splicer{lines: strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")}
	if err := text.mapping(spec, before, after, written); err != nil {
		return nil, err
	}
	slices.SortStableFunc(text.edits, func(a, b lineEdit) int { return b.start - a.start })
	for _, e := range text.edits {
		text.lines = slices.Replace(text.lines, e.start, e.end, e.lines...)
	}
	return []byte(strings.Join(text.lines, eol)), nil
}

type splicer struct {
	lines []string
	edits []lineEdit
}

func (s *splicer) mapping(m *yaml.Node, before, after map[string]any, written *yaml.Node) error {
	if m.Kind != yaml.MappingNode || m.Style&yaml.FlowStyle != 0 || len(m.Content) == 0 {
		return errOtherStyle
	}
	indent := m.Content[0].Column - 1
	var added []string
	for _, key := range changedKeys(before, after) {
		at, next := keyAt(m, key), valueAt(written, key)
		if at < 0 {
			if next == nil {
				continue
			}
			lines, err := entry(key, next, indent)
			if err != nil {
				return err
			}
			added = append(added, lines...)
			continue
		}
		if err := s.field(m, at, before[key], after[key], next, indent); err != nil {
			return err
		}
	}
	if len(added) > 0 {
		last := len(m.Content) - 2
		end := s.end(m.Content[last], m.Content[last+1], indent)
		s.edits = append(s.edits, lineEdit{end, end, added})
	}
	return nil
}

// field changes the value of the key at m.Content[at]. next is nil when it goes.
func (s *splicer) field(m *yaml.Node, at int, before, after any, next *yaml.Node, indent int) error {
	key, value := m.Content[at], m.Content[at+1]
	start, end := key.Line-1, s.end(key, value, indent)
	if next == nil {
		s.edits = append(s.edits, lineEdit{start: start, end: end})
		return nil
	}
	from, fromMap := before.(map[string]any)
	to, toMap := after.(map[string]any)
	if fromMap && toMap && len(to) > 0 && value.Kind == yaml.MappingNode && value.Style&yaml.FlowStyle == 0 && value.Line > key.Line {
		return s.mapping(value, from, to, next)
	}
	if items, isList := after.([]any); isList && len(items) > 0 && value.Kind == yaml.SequenceNode && value.Style&yaml.FlowStyle == 0 && value.Line > key.Line {
		lines, err := s.list(value, items, next, key.Line, end)
		if err != nil {
			return err
		}
		s.edits = append(s.edits, lineEdit{key.Line, end, lines})
		return nil
	}
	lines, err := entry(key.Value, next, indent)
	if err != nil {
		return err
	}
	s.edits = append(s.edits, lineEdit{start, end, lines})
	return nil
}

// list writes the items of a list, which stands from line begin to before end. One that stays keeps its lines, with the comments above it.
func (s *splicer) list(value *yaml.Node, after []any, written *yaml.Node, begin, end int) ([]string, error) {
	starts := make([]int, len(value.Content)+1)
	starts[len(value.Content)] = end
	for i, item := range value.Content {
		start := item.Line - 1
		for start > begin && strings.HasPrefix(strings.TrimSpace(s.lines[start-1]), "#") {
			start--
		}
		starts[i] = start
	}
	used := make([]bool, len(value.Content))
	// What is left between the key and the first item.
	out := slices.Clone(s.lines[begin:starts[0]])
	for j, want := range after {
		i := slices.IndexFunc(value.Content, func(n *yaml.Node) bool {
			return !used[slices.Index(value.Content, n)] && reflect.DeepEqual(plain(n), want)
		})
		if i >= 0 {
			used[i] = true
			out = append(out, s.lines[starts[i]:starts[i+1]]...)
			continue
		}
		raw, err := encodeYAML(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{written.Content[j]}})
		if err != nil {
			return nil, err
		}
		out = append(out, indented(raw, value.Column-1)...)
	}
	return out, nil
}

// plain is the value of a node as JSON would give it.
func plain(n *yaml.Node) any {
	var v, out any
	if n.Decode(&v) != nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

// end is the line after the last one of a field: those that stand further in, and the items of a list at the same place.
func (s *splicer) end(key, value *yaml.Node, indent int) int {
	i := max(key.Line, value.Line)
	for ; i < len(s.lines); i++ {
		line := s.lines[i]
		text := strings.TrimLeft(line, " ")
		if text == "" {
			continue
		}
		at := len(line) - len(text)
		if at > indent || (at == indent && value.Kind == yaml.SequenceNode && (text == "-" || strings.HasPrefix(text, "- "))) {
			continue
		}
		break
	}
	block := value.Kind == yaml.ScalarNode && value.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0
	for i > max(key.Line, value.Line) {
		text := strings.TrimSpace(s.lines[i-1])
		if text != "" && (block || !strings.HasPrefix(text, "#")) {
			break
		}
		i--
	}
	return i
}

func entry(key string, value *yaml.Node, indent int) ([]string, error) {
	raw, err := encodeYAML(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: key}, value}})
	if err != nil {
		return nil, err
	}
	return indented(raw, indent), nil
}

func indented(raw []byte, by int) []string {
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = strings.Repeat(" ", by) + line
		}
	}
	return lines
}
