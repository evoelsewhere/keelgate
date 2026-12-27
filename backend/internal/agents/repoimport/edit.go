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
	i := slices.IndexFunc(kinds, func(k struct{ manifest, declared string }) bool { return k.declared == kind })
	if i < 0 {
		return nil, ErrNoResource
	}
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
				return nil, invalid("%s: %s", path, err)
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
	return nil, ErrNoResource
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

// ErrSame is a change that changes nothing in the file.
var ErrSame = errors.New("nothing changes in the repository")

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
	want := merged(held, from, to)
	if reflect.DeepEqual(want, held) {
		return "", nil, ErrSame
	}
	written, err := yamlNode(after)
	if err != nil {
		return "", nil, err
	}
	// The lines first. Where the file is written in another way than usual, the whole document is written anew.
	for _, write := range []func() ([]byte, error){
		func() ([]byte, error) { return spliced(s.files[doc.path], doc.spec, from, to, written) },
		func() ([]byte, error) { return doc.rewritten(from, to, written) },
	} {
		content, writeErr := write()
		if writeErr != nil {
			err = writeErr
			continue
		}
		next := &Source{raw: s.raw, file: s.file, files: maps.Clone(s.files)}
		next.files[doc.path] = content
		got, readErr := next.specOf(kind, name)
		if readErr == nil && reflect.DeepEqual(got, want) {
			return doc.path, content, nil
		}
		err = errors.Join(errors.New("the file would not say what was asked for"), readErr)
	}
	return "", nil, err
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

// merged is held with what changes from before to after.
func merged(held, before, after map[string]any) map[string]any {
	out := maps.Clone(held)
	if out == nil {
		out = map[string]any{}
	}
	for _, key := range changedKeys(before, after) {
		next, stays := after[key]
		if !stays {
			delete(out, key)
			continue
		}
		from, fromMap := before[key].(map[string]any)
		to, toMap := next.(map[string]any)
		has, hasMap := out[key].(map[string]any)
		if fromMap && toMap && hasMap {
			next = merged(has, from, to)
		}
		out[key] = next
	}
	return out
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
	if fromMap && toMap && value.Kind == yaml.MappingNode && value.Style&yaml.FlowStyle == 0 && value.Line > key.Line {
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
