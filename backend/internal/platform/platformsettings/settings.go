// Package platformsettings holds what the platform settings of the console share between services: the keys, the
// defaults, the bounds, the file config-sync writes and the values an operator set in a file.
package platformsettings

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
)

// The keys of the settings.
const (
	KeyProductName        = "product_name"
	KeyTheme              = "theme"
	KeyEventRetentionDays = "event_retention_days"
	// KeyRunRecordDays is for how many days the messages and events of an ended run are kept. 0 keeps them for good.
	KeyRunRecordDays    = "run_record_days"
	KeyEnvironmentSizes = "environment_sizes"
	// KeyDisabledSoftware names the catalog entries turned off, and KeyAcceptedTerms those whose terms were accepted.
	KeyDisabledSoftware = "disabled_software"
	KeyAcceptedTerms    = "accepted_terms"
)

// Keys lists every setting in the order the API returns them.
var Keys = []string{
	KeyProductName, KeyTheme, KeyEventRetentionDays, KeyRunRecordDays, KeyEnvironmentSizes, KeyDisabledSoftware, KeyAcceptedTerms,
}

// Bounds. Those of the product name are the ones of the theme contract, and MaxThemeBytes is what the theme loader of
// the console reads.
const (
	MaxProductNameRunes = 40
	MinRetentionDays    = 1
	MaxRetentionDays    = 3650
	MaxThemeBytes       = 64 * 1024
	// MinRunRecordDays leaves a week to look at a run, to grade it and to run it again.
	MinRunRecordDays = 7

	// DefaultRetentionDays is how long events are kept when nothing says otherwise.
	DefaultRetentionDays = 30
)

var productNamePattern = regexp.MustCompile(`^[\p{L}\p{N} .\-&']+$`)

// ErrInvalid is a value outside the bounds of its setting. Its message is for the person who entered the value.
var ErrInvalid = errors.New("invalid value")

// Size is a sandbox's CPU, memory and local disk, as quantities such as 4Gi.
type Size struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
	Disk   string `json:"disk"`
}

// Sizes are the default and the largest size of an environment. An empty dimension of the largest size is automatic:
// what the server can run.
type Sizes struct {
	Default Size `json:"default"`
	Max     Size `json:"max"`
}

// DefaultSizes are the sizes of an environment when nothing says otherwise. The largest size is automatic.
func DefaultSizes() Sizes {
	return Sizes{Default: Size{CPU: "2", Memory: "4Gi", Disk: "10Gi"}}
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

// CheckProductName applies the length and characters of the theme contract.
func CheckProductName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return invalid("the product name is empty")
	case utf8.RuneCountInString(name) > MaxProductNameRunes:
		return invalid("the product name is longer than %d characters", MaxProductNameRunes)
	case !productNamePattern.MatchString(name):
		return invalid("the product name takes letters, digits, spaces and . - & '")
	}
	return nil
}

// CheckRetentionDays applies the bounds of the days events are kept.
func CheckRetentionDays(days int) error {
	if days < MinRetentionDays || days > MaxRetentionDays {
		return invalid("events are kept %d to %d days", MinRetentionDays, MaxRetentionDays)
	}
	return nil
}

// CheckRunRecordDays applies the bounds of the days a run's messages and events are kept, 0 being for good.
func CheckRunRecordDays(days int) error {
	if days != 0 && (days < MinRunRecordDays || days > MaxRetentionDays) {
		return invalid("the messages and events of runs are kept %d to %d days, or 0 to keep them for good", MinRunRecordDays, MaxRetentionDays)
	}
	return nil
}

// Check requires the default to be quantities above zero, and each dimension of the largest size to be one that holds
// the default or empty.
func (s Sizes) Check() error {
	for _, d := range []struct {
		name, def, max string
		parse          func(string) (int64, error)
	}{
		{"cpu", s.Default.CPU, s.Max.CPU, quantity.ParseMilli},
		{"memory", s.Default.Memory, s.Max.Memory, quantity.Parse},
		{"disk", s.Default.Disk, s.Max.Disk, quantity.Parse},
	} {
		def, err := d.parse(d.def)
		if err != nil || def <= 0 {
			return invalid("default.%s must be a quantity above zero", d.name)
		}
		if d.max == "" {
			continue
		}
		largest, err := d.parse(d.max)
		if err != nil || largest <= 0 {
			return invalid("max.%s must be a quantity above zero, or empty for automatic", d.name)
		}
		if def > largest {
			return invalid("default.%s %s is above max.%s %s", d.name, d.def, d.name, d.max)
		}
	}
	return nil
}
