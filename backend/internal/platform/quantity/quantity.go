// Package quantity parses the sizes an operator writes in configuration and in environments: memory and disk as
// "512Mi" or "4Gi", CPU as "2" or "500m". It reads the binary (Ki, Mi, Gi, Ti) and decimal (k, M, G, T) suffixes.
package quantity

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ErrInvalid reports a string that is not a quantity.
var ErrInvalid = errors.New("invalid quantity")

// maxUnits is the most base units a quantity has: 1 PiB for memory and disk. Sums of quantities stay far below the
// end of int64, where one more would turn them negative.
const maxUnits = 1 << 50

var suffixes = []struct {
	suffix string
	mult   float64
}{
	{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40},
	{"k", 1e3}, {"K", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12},
}

// Parse reads a quantity as a number of base units: bytes for memory and disk, CPUs for CPU. A fractional result
// is rounded up.
func Parse(s string) (int64, error) {
	v, err := parse(s)
	if err != nil {
		return 0, err
	}
	return int64(math.Ceil(v)), nil
}

// ParseMilli reads a quantity as thousandths of a unit, so "500m" is 500 and "2" is 2000.
func ParseMilli(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if n, ok := strings.CutSuffix(s, "m"); ok {
		v, err := strconv.ParseFloat(n, 64)
		if err != nil || v < 0 || v > maxUnits || math.IsNaN(v) {
			return 0, fmt.Errorf("%w: %q", ErrInvalid, s)
		}
		return int64(math.Ceil(v)), nil
	}
	v, err := parse(s)
	if err != nil {
		return 0, err
	}
	return int64(math.Ceil(v * 1000)), nil
}

func parse(s string) (float64, error) {
	orig := s
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("%w: empty", ErrInvalid)
	}
	mult := 1.0
	for _, sf := range suffixes {
		if n, ok := strings.CutSuffix(s, sf.suffix); ok {
			s, mult = n, sf.mult
			break
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, fmt.Errorf("%w: %q", ErrInvalid, orig)
	}
	if v *= mult; v > maxUnits {
		return 0, fmt.Errorf("%w: %q is too large", ErrInvalid, orig)
	}
	return v, nil
}

// Bytes is a size in bytes that reads from a configuration string such as "220Mi" or from a number.
type Bytes int64

// UnmarshalJSON implements json.Unmarshaler, which the configuration loader's decode hook uses.
func (b *Bytes) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		var n float64
		if numErr := json.Unmarshal(data, &n); numErr != nil {
			return fmt.Errorf("%w: %s", ErrInvalid, data)
		}
		*b = Bytes(n)
		return nil
	}
	v, err := Parse(s)
	if err != nil {
		return err
	}
	*b = Bytes(v)
	return nil
}

// Int64 returns the size in bytes.
func (b Bytes) Int64() int64 { return int64(b) }
