package source

import (
	"regexp"
	"slices"
	"strings"
)

// A plugin asks its user for options and refers to them as ${user_config.KEY},
// or for Cursor's variables as ${KEY}. The reader fills nothing: the values
// are the user's and come later.

var (
	userConfigRef = regexp.MustCompile(`\$\{user_config\.([A-Za-z0-9_\-]+)\}`)
	// optionEnv is how a program reads an option from its environment.
	optionEnv = regexp.MustCompile(`CLAUDE_PLUGIN_OPTION_([A-Za-z0-9_]+)`)
)

type optionRefs struct {
	// sensitive holds the declared keys and whether each is secret.
	sensitive map[string]bool
	// bare says that ${KEY} of a declared key is a reference too.
	bare bool
}

func newOptionRefs(format Format, options []Option) optionRefs {
	refs := optionRefs{sensitive: map[string]bool{}, bare: format == FormatCursor}
	for _, o := range options {
		refs.sensitive[o.Key] = o.Sensitive
	}
	return refs
}

// keys returns the option keys that s refers to.
func (o optionRefs) keys(s string) []string {
	var out []string
	for _, m := range userConfigRef.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	for _, m := range optionEnv.FindAllStringSubmatch(s, -1) {
		for key := range o.sensitive {
			if strings.EqualFold(key, m[1]) {
				out = append(out, key)
			}
		}
	}
	if o.bare {
		for _, m := range variable.FindAllStringSubmatch(s, -1) {
			if name := variableName(m[1]); o.declared(name) {
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	out = slices.Compact(out)
	return out[:min(len(out), maxListed)]
}

func (o optionRefs) declared(key string) bool {
	_, ok := o.sensitive[key]
	return ok
}

// secret reports whether the value of an option is one that is never kept.
func (o optionRefs) secret(key string) bool {
	if sensitive, ok := o.sensitive[key]; ok {
		return sensitive
	}
	return credentialName.MatchString(key)
}

// onlyOption returns the key when an option is the one thing in s that someone
// has to fill.
func (o optionRefs) onlyOption(s string) (string, bool) {
	keys := o.keys(s)
	if len(keys) != 1 || secretShape.MatchString(s) || userInfo.MatchString(s) {
		return "", false
	}
	others := slices.DeleteFunc(placeholdersOf(s), func(name string) bool { return name == "user_config."+keys[0] || o.bare && name == keys[0] })
	return keys[0], len(others) == 0
}

// of returns the option keys that the Markdown of files refers to.
func (o optionRefs) of(files []SkillFile) []string {
	var out []string
	for _, f := range files {
		if !f.Binary && strings.HasSuffix(strings.ToLower(f.Path), ".md") {
			out = append(out, o.keys(string(f.Data))...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
