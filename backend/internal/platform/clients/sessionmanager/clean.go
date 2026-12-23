package sessionmanager

import (
	"strings"
	"unicode"
)

// MaxFieldRunes caps each value from outside that the agent reads in a line the platform wrote.
const MaxFieldRunes = 200

// CleanField makes a value from outside, such as a name or a title, safe to put in a line the platform writes for
// the agent. It drops control, format and line or paragraph separator characters and the delimiters those lines
// use (brackets, parentheses, angle brackets and commas), trims the result and cuts it to MaxFieldRunes runes.
func CleanField(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune("[]()<>,", r) || unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > MaxFieldRunes {
		s = string(r[:MaxFieldRunes])
	}
	return s
}
