package repoimport

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/suggest"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// DefaultFolder is where Write puts the resources when nobody names a folder.
const DefaultFolder = "keelgate"

var folderPart = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)

// Resource is an item to write into a repository. Kind is the declarative kind, and Spec the spec of its resource.
type Resource struct {
	Kind string
	Name string
	Spec json.RawMessage
}

// CleanFolder returns the folder as keelgate.yml names it, DefaultFolder for "".
func CleanFolder(folder string) (string, error) {
	folder = strings.Trim(strings.TrimSpace(folder), "/")
	if folder == "" {
		return DefaultFolder, nil
	}
	for part := range strings.SplitSeq(folder, "/") {
		if !folderPart.MatchString(part) {
			return "", invalid("%q is not a folder. Use letters, digits, dots, hyphens and underscores, and no name that starts with a dot", folder)
		}
	}
	return folder, nil
}

// Write returns the files of a repository that holds the items: keelgate.yml, and one file for each item in the folder.
// They are read as an import reads them, so what it returns can be imported.
func Write(file File, folder string, items []Resource) (map[string][]byte, *Bundle, error) {
	folder, err := CleanFolder(folder)
	if err != nil {
		return nil, nil, err
	}
	file.Version, file.Resources = Version, []string{folder}
	raw, err := yamlOf(file)
	if err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{}
	for _, item := range items {
		data, itemErr := resourceYAML(item)
		if itemErr != nil {
			return nil, nil, itemErr
		}
		files[path.Join(folder, item.Kind, item.Name+".yaml")] = data
	}
	read, err := parseFile(raw)
	if err != nil {
		return nil, nil, err
	}
	b, err := parse(raw, read, files, "")
	if err != nil {
		return nil, nil, err
	}
	files[FileName] = raw
	return files, b, nil
}

// CheckResource says what is wrong with an item that a repository is to hold, "" for nothing. It does not look at what the item
// names.
func CheckResource(item Resource) (string, error) {
	data, err := resourceYAML(item)
	if err != nil {
		return "", err
	}
	if _, err = manifest.LoadRepository(map[string][]byte{item.Name: data}, "", kinds[0].manifest, kinds[1].manifest, kinds[2].manifest); err != nil {
		return err.Error(), nil
	}
	return "", nil
}

// Occupied says what stands in the way of a new factory in the repository: a keelgate.yml, or resources in the folder, which
// an import would read too. "" is for nothing.
func Occupied(open Open, folder string) (found string, err error) {
	err = open(func(r io.Reader) error {
		return suggest.Walk(r, suggest.DefaultArchiveLimits, func(name string, h *tar.Header, _ io.Reader) error {
			if h.Typeflag == tar.TypeReg && (slices.Contains(fileNames, name) || isResource(name) && holds(folder, name)) && found == "" {
				found = name
			}
			return nil
		})
	})
	return found, err
}

func resourceYAML(item Resource) ([]byte, error) {
	i := slices.IndexFunc(kinds, func(k struct{ manifest, declared string }) bool { return k.declared == item.Kind })
	if i < 0 {
		return nil, fmt.Errorf("a repository cannot hold %s", item.Kind)
	}
	return yamlOf(struct {
		APIVersion string            `json:"apiVersion"`
		Kind       string            `json:"kind"`
		Metadata   map[string]string `json:"metadata"`
		Spec       json.RawMessage   `json:"spec"`
	}{v1.APIVersion, kinds[i].manifest, map[string]string{"name": item.Name}, item.Spec})
}

// yamlOf writes v as YAML in the order of its fields, with a text of several lines as a block.
func yamlOf(v any) ([]byte, error) {
	node, err := yamlNode(v)
	if err != nil {
		return nil, err
	}
	return encodeYAML(node)
}

func encodeYAML(node *yaml.Node) ([]byte, error) {
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(node); err != nil {
		return nil, fmt.Errorf("write YAML: %w", err)
	}
	err := enc.Close()
	return out.Bytes(), err
}

// yamlNode is v, which JSON can write, as a YAML node that keeps the order of the fields.
func yamlNode(v any) (*yaml.Node, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode for YAML: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return nextNode(dec)
}

func nextNode(dec *json.Decoder) (*yaml.Node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("encode for YAML: %w", err)
	}
	switch t := tok.(type) {
	case json.Delim:
		n := &yaml.Node{Kind: yaml.SequenceNode}
		if t == '{' {
			n.Kind = yaml.MappingNode
		}
		for dec.More() {
			child, childErr := nextNode(dec)
			if childErr != nil {
				return nil, childErr
			}
			n.Content = append(n.Content, child)
		}
		if _, err = dec.Token(); err != nil && err != io.EOF { //nolint:errorlint // Token returns io.EOF as it is.
			return nil, fmt.Errorf("encode for YAML: %w", err)
		}
		return n, nil
	default:
		// Encode puts quotes around a text such as "yes" or "1:20", which a reader of YAML 1.1 takes for something else.
		n := &yaml.Node{}
		if num, ok := t.(json.Number); ok {
			t = number(num)
		}
		if err = n.Encode(t); err != nil {
			return nil, fmt.Errorf("encode for YAML: %w", err)
		}
		return n, nil
	}
}

func number(n json.Number) any {
	if i, err := n.Int64(); err == nil {
		return i
	}
	f, _ := n.Float64()
	return f
}
