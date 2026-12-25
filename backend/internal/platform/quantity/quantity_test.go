package quantity

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestParse(t *testing.T) {
	cases := map[string]int64{"0": 0, "1024": 1024, "1Ki": 1024, "220Mi": 220 << 20, "4Gi": 4 << 30, "1.5Gi": 3 << 29, "2k": 2000, "1M": 1000000, "1Ti": 1 << 40}
	for in, want := range cases {
		if got, err := Parse(in); err != nil || got != want {
			t.Errorf("Parse(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "Gi", "-1", "abc", "1Xi", "1..5", "9000000T", "1e300", "1e300Gi"} {
		if _, err := Parse(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("Parse(%q) err = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestParseMilli(t *testing.T) {
	for in, want := range map[string]int64{"2": 2000, "500m": 500, "0.5": 500, "1500m": 1500} {
		if got, err := ParseMilli(in); err != nil || got != want {
			t.Errorf("ParseMilli(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"x", "1e300", "1e300m"} {
		if _, err := ParseMilli(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseMilli(%q) err = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestBytesUnmarshal(t *testing.T) {
	var v struct {
		A Bytes `json:"a"`
		B Bytes `json:"b"`
	}
	if err := json.Unmarshal([]byte(`{"a":"220Mi","b":1024}`), &v); err != nil || v.A != 220<<20 || v.B != 1024 {
		t.Fatalf("v = %+v, err = %v", v, err)
	}
	if err := json.Unmarshal([]byte(`{"a":"junk"}`), &v); err == nil {
		t.Error("accepted junk")
	}
}
