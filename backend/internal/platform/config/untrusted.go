package config

import (
	"errors"
	"fmt"

	"go.yaml.in/yaml/v3"
)

// The parse of a YAML document nobody here wrote, such as a file of a repository. It is not configuration: it is read
// into plain values, with no struct, no overlay and no secret.

// ErrUntrustedYAML is a document over one of the bounds.
var ErrUntrustedYAML = errors.New("the YAML document is over the limits")

// YAMLLimits bound an untrusted document.
type YAMLLimits struct {
	// Bytes bounds the document, Depth its nesting and Nodes the values it holds once its aliases are followed.
	Bytes, Depth, Nodes int
}

// UntrustedYAML reads the first document of data into nil, string, []any and map[string]any. Every scalar is its
// text. Aliases and merge keys are followed within the limits, so that a document cannot grow past them.
func UntrustedYAML(data []byte, limits YAMLLimits) (any, error) {
	if len(data) > limits.Bytes {
		return nil, fmt.Errorf("%w: it has more than %d bytes", ErrUntrustedYAML, limits.Bytes)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	w := yamlWalk{limits: limits}
	return w.value(doc.Content[0], 0)
}

type yamlWalk struct {
	limits YAMLLimits
	nodes  int
}

// value converts a node. An alias counts as a level, which ends one that holds itself.
func (w *yamlWalk) value(n *yaml.Node, depth int) (any, error) {
	if w.nodes++; w.nodes > w.limits.Nodes {
		return nil, fmt.Errorf("%w: it holds more than %d values", ErrUntrustedYAML, w.limits.Nodes)
	}
	if depth > w.limits.Depth {
		return nil, fmt.Errorf("%w: it is nested deeper than %d", ErrUntrustedYAML, w.limits.Depth)
	}
	switch n.Kind {
	case yaml.AliasNode:
		return w.value(n.Alias, depth+1)
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			v, err := w.value(c, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.MappingNode:
		return w.mapping(n, depth)
	default:
		if n.ShortTag() == "!!null" {
			return nil, nil
		}
		return n.Value, nil
	}
}

// mapping converts a mapping. Its own keys win over merged ones, and an earlier merge over a later one.
func (w *yamlWalk) mapping(n *yaml.Node, depth int) (map[string]any, error) {
	out := make(map[string]any, len(n.Content)/2)
	var merged []any
	for i := 0; i+1 < len(n.Content); i += 2 {
		v, err := w.value(n.Content[i+1], depth+1)
		if err != nil {
			return nil, err
		}
		switch key := n.Content[i]; {
		case key.ShortTag() == "!!merge":
			if list, ok := v.([]any); ok {
				merged = append(merged, list...)
			} else {
				merged = append(merged, v)
			}
		case key.Kind == yaml.ScalarNode:
			out[key.Value] = v
		}
	}
	for _, m := range merged {
		from, _ := m.(map[string]any)
		for k, v := range from {
			// A merged key is a value too: many merges of a large mapping are bounded like the rest.
			if w.nodes++; w.nodes > w.limits.Nodes {
				return nil, fmt.Errorf("%w: it holds more than %d values", ErrUntrustedYAML, w.limits.Nodes)
			}
			if _, own := out[k]; !own {
				out[k] = v
			}
		}
	}
	return out, nil
}
