package secretbox

import (
	"fmt"
	"io"
	"log/slog"
	"strconv"
)

// redacted stands for a Secret wherever it is printed or encoded.
const redacted = "[redacted]"

// Secret is a credential in clear text. Printing, logging and encoding it give
// "[redacted]"; only Reveal returns the value. A struct that holds one must
// keep it in an exported field, because fmt calls no method on an unexported one.
type Secret string

// Reveal returns the value. Call it only where the credential is used.
func (s Secret) Reveal() string { return string(s) }

// String implements fmt.Stringer.
func (Secret) String() string { return redacted }

// GoString implements fmt.GoStringer.
func (Secret) GoString() string { return redacted }

// Format implements fmt.Formatter, so that no verb, %d included, prints the value.
func (Secret) Format(f fmt.State, verb rune) {
	if verb == 'q' {
		_, _ = io.WriteString(f, strconv.Quote(redacted))
		return
	}
	_, _ = io.WriteString(f, redacted)
}

// LogValue implements slog.LogValuer.
func (Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalJSON implements json.Marshaler. Decoding reads the value.
func (Secret) MarshalJSON() ([]byte, error) { return []byte(strconv.Quote(redacted)), nil }
