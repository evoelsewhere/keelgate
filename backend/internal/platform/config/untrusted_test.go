package config_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
)

var limits = config.YAMLLimits{Bytes: 4 << 10, Depth: 16, Nodes: 1000}

func TestUntrustedYAMLReadsPlainValues(t *testing.T) {
	t.Parallel()
	got, err := config.UntrustedYAML([]byte(`
a: &a {image: x, port: 1}
b: &b {image: y, user: u}
c: {<<: [*a, *b], port: 2, none: ~}
d: [*a]
`), limits)
	if err != nil {
		t.Fatal(err)
	}
	doc := got.(map[string]any)
	want := map[string]any{"image": "x", "port": "2", "user": "u", "none": nil}
	if !reflect.DeepEqual(doc["c"], want) {
		t.Errorf("c = %#v", doc["c"])
	}
	if list := doc["d"].([]any); len(list) != 1 {
		t.Errorf("d = %#v", list)
	}
	if empty, err := config.UntrustedYAML(nil, limits); err != nil || empty != nil {
		t.Errorf("empty = %v, %v", empty, err)
	}
}

func TestUntrustedYAMLHoldsItsBounds(t *testing.T) {
	t.Parallel()
	bomb := "a: &a [x,x,x,x,x,x,x,x,x]\n"
	for i := 'b'; i <= 'i'; i++ {
		bomb += fmt.Sprintf("%c: &%c [*%c,*%c,*%c,*%c,*%c,*%c,*%c,*%c,*%c]\n", i, i, i-1, i-1, i-1, i-1, i-1, i-1, i-1, i-1, i-1)
	}
	merges := "a: &a {"
	for i := range 100 {
		merges += fmt.Sprintf("k%d: 1,", i)
	}
	merges += "}\nb: {<<: [" + strings.Repeat("*a,", 50) + "]}\n"
	for name, doc := range map[string]string{
		"size":    "a: " + strings.Repeat("x", 5<<10),
		"depth":   "a: " + strings.Repeat("[", 40) + strings.Repeat("]", 40),
		"aliases": bomb,
		"merges":  merges,
		"itself":  "a: &a\n  <<: *a\n",
	} {
		if _, err := config.UntrustedYAML([]byte(doc), limits); !errors.Is(err, config.ErrUntrustedYAML) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, doc := range map[string]string{"broken": "a: [", "very deep": strings.Repeat("[", 4000)} {
		if _, err := config.UntrustedYAML([]byte(doc), limits); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
