package secretbox

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func testBox(t *testing.T, fill byte) *Box {
	t.Helper()
	b, err := New(bytes.Repeat([]byte{fill}, keySize))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSealOpen(t *testing.T) {
	box := testBox(t, 1)
	place := ProviderAPIKeyPlace("anthropic")
	sealed, err := box.Seal(place, []byte("made-up-value"))
	if err != nil {
		t.Fatal(err)
	}
	if !Sealed([]byte(sealed)) || Sealed([]byte("made-up-value")) || strings.Contains(sealed, "made-up") {
		t.Errorf("sealed = %q", sealed)
	}
	got, err := box.Open(place, sealed)
	if err != nil || string(got) != "made-up-value" {
		t.Errorf("open = %q, %v", got, err)
	}
	again, _ := box.Seal(place, []byte("made-up-value"))
	if again == sealed {
		t.Error("two seals of one value are equal: the nonce repeats")
	}
	for name, try := range map[string]func() ([]byte, error){
		"another place": func() ([]byte, error) { return box.Open(ProviderAPIKeyPlace("openai"), sealed) },
		"another key":   func() ([]byte, error) { return testBox(t, 2).Open(place, sealed) },
		"not sealed":    func() ([]byte, error) { return box.Open(place, "made-up-value") },
		"not base64":    func() ([]byte, error) { return box.Open(place, prefix+"%%%") },
		"too short":     func() ([]byte, error) { return box.Open(place, prefix+"AAAA") },
		"changed":       func() ([]byte, error) { return box.Open(place, sealed[:len(sealed)-4]+"AAA=") },
	} {
		if _, err := try(); !errors.Is(err, ErrOpen) {
			t.Errorf("%s: err = %v, want ErrOpen", name, err)
		}
	}
	if _, err := box.Seal("", nil); err == nil {
		t.Error("sealed for no place")
	}
}

func TestLoad(t *testing.T) {
	good := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, keySize))
	t.Setenv(EnvKey, good)
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"unset":      "",
		"not base64": "not-base64-!!!",
		"too short":  base64.StdEncoding.EncodeToString([]byte("short-value")),
	} {
		t.Setenv(EnvKey, value)
		_, err := Load()
		if !errors.Is(err, ErrKey) {
			t.Errorf("%s: err = %v, want ErrKey", name, err)
		}
		if value != "" && strings.Contains(err.Error(), value) {
			t.Errorf("%s: the error carries the value", name)
		}
	}
	if _, err := New([]byte("short")); !errors.Is(err, ErrKey) {
		t.Errorf("New with a short key = %v", err)
	}
}

func TestSecretIsNeverPrinted(t *testing.T) {
	const value = "marker-7f3a9c"
	s := Secret(value)
	holder := struct {
		Key Secret `json:"key"`
	}{s}
	encoded, err := json.Marshal(holder)
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	logging.NewLoggerWithOutput(&log).Info(t.Context(), "x", logging.Field{Key: "key", Value: s}, logging.Field{Key: "holder", Value: holder})
	printed := string(encoded) + log.String() + s.String() + s.LogValue().String()
	for _, verb := range []string{"%s", "%v", "%+v", "%#v", "%q", "%x", "%X", "%d"} {
		printed += fmt.Sprintf(verb, s) + fmt.Sprintf(verb, holder) + fmt.Sprintf(verb, &holder)
	}
	if strings.Contains(printed, "marker") || strings.Contains(printed, fmt.Sprintf("%x", value)) {
		t.Errorf("the value was printed: %s", printed)
	}
	if err := json.Unmarshal([]byte(`{"key":"`+value+`"}`), &holder); err != nil || holder.Key.Reveal() != value {
		t.Errorf("decode = %q, %v", holder.Key.Reveal(), err)
	}
}
