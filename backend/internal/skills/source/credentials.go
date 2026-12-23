package source

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

// A credential value is never kept: only the name of where it goes.

var (
	credentialName = regexp.MustCompile(`(?i)(token|secret|password|passwd|api[-_]?key|auth|credential|cookie)`)
	// queryName are parameters of an address that carry a secret under a short name.
	queryName   = regexp.MustCompile(`(?i)^(key|sig|signature|code|pat|jwt|sas)$`)
	variable    = regexp.MustCompile(`\$\{([^{}]*)\}`)
	secretShape = regexp.MustCompile(`\b(sk-[A-Za-z0-9_\-]{6,}|gh[opsur]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_\-]{16,}|xox[abprs]-[A-Za-z0-9\-]{10,}|AKIA[0-9A-Z]{16}|eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]+)`)
	userInfo    = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://)[^/?#\s"']*@`)
	schemeValue = regexp.MustCompile(`(?i)^(bearer|basic)\s+[^$\s]`)
	// safePrefix is literal text before a placeholder that cannot itself be a secret.
	safePrefix     = regexp.MustCompile(`(?i)^(bearer |basic |token |apikey |[a-z]{1,20}[=:] ?)`)
	credentialFlag = regexp.MustCompile(`(?i)^--?[a-z0-9_\-]*(token|secret|password|passwd|api[-_]?key|auth|credential|cookie)[a-z0-9_\-]*$`)
	// pathFlag names a flag that says where a credential is, not what it is.
	pathFlag     = regexp.MustCompile(`(?i)[-_](file|path|type|url|env|dir|method|mode)$`)
	headerArg    = regexp.MustCompile(`^([A-Za-z0-9\-]+)(:\s*)((?i:bearer |basic |token )?)(.+)$`)
	assignArg    = regexp.MustCompile(`^([A-Za-z0-9_.\-]+)=(.+)$`)
	rootVarNames = []string{"CLAUDE_PLUGIN_ROOT", "CLAUDE_PLUGIN_DATA", "PLUGIN_ROOT", "PLUGIN_DATA", "CURSOR_PLUGIN_ROOT", "CODEX_PLUGIN_ROOT", "COPILOT_PLUGIN_ROOT", "COPILOT_PLUGIN_DATA"}
)

// hidden stands where a literal credential was.
const hidden = "${CREDENTIAL}"

func variableName(inner string) string {
	name, _, _ := strings.Cut(inner, ":-")
	return strings.TrimPrefix(name, "env:")
}

// placeholdersOf returns the variables of s that someone has to fill.
func placeholdersOf(s string) []string {
	var out []string
	for _, m := range variable.FindAllStringSubmatch(s, -1) {
		if name := variableName(m[1]); name != "" && !slices.Contains(rootVarNames, name) {
			out = append(out, clip(name, maxPluginName))
		}
	}
	return out
}

func isCredential(name, value string) bool {
	return credentialName.MatchString(name) || len(placeholdersOf(value)) > 0 || secretShape.MatchString(value) ||
		userInfo.MatchString(value) || schemeValue.MatchString(value)
}

// prefixOf is the literal scheme before a credential, such as "Bearer ".
func prefixOf(value string) string { return safePrefix.FindString(value) }

// scrubText removes what reads like a secret from free text.
func scrubText(s string) string {
	s = userInfo.ReplaceAllString(s, "$1")
	s = secretShape.ReplaceAllLiteralString(s, hidden)
	return variable.ReplaceAllStringFunc(s, func(v string) string {
		name, _, hasDefault := strings.Cut(v[2:len(v)-1], ":-")
		if hasDefault && credentialName.MatchString(name) {
			return "${" + name + "}"
		}
		return v
	})
}

func literal(s string) bool { return !variable.MatchString(s) }

// scrubArgs removes secrets given on a command line.
func scrubArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = scrubArg(a)
		if i > 0 && credentialFlag.MatchString(args[i-1]) && !pathFlag.MatchString(args[i-1]) && !strings.HasPrefix(a, "-") && literal(a) {
			out[i] = hidden
		}
	}
	return out
}

func scrubArg(a string) string {
	if m := headerArg.FindStringSubmatch(a); m != nil && credentialName.MatchString(m[1]) && literal(m[4]) && !strings.HasPrefix(m[4], "//") {
		return m[1] + m[2] + m[3] + hidden
	}
	if m := assignArg.FindStringSubmatch(a); m != nil && credentialName.MatchString(m[1]) && !pathFlag.MatchString(m[1]) && literal(m[2]) {
		return m[1] + "=" + hidden
	}
	return scrubText(a)
}

// safeAddress returns an address without a user name, a password or a secret
// parameter.
func safeAddress(raw string) string {
	raw = userInfo.ReplaceAllString(raw, "$1")
	base, query, hasQuery := strings.Cut(raw, "?")
	if !hasQuery {
		return scrubText(raw)
	}
	query, _, _ = strings.Cut(query, "#")
	params := strings.Split(query, "&")
	for i, p := range params {
		key, value, ok := strings.Cut(p, "=")
		if ok && literal(value) && (credentialName.MatchString(key) || queryName.MatchString(key) || secretShape.MatchString(value)) {
			params[i] = fmt.Sprintf("%s=${%s}", key, strings.ToUpper(key))
		}
	}
	return scrubText(base + "?" + strings.Join(params, "&"))
}

// isOwnComputer reports whether an address names the author's computer or
// private network, which a run cannot reach.
func isOwnComputer(raw string) bool {
	_, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return false
	}
	if at := strings.IndexAny(rest, "/?#"); at >= 0 {
		rest = rest[:at]
	}
	host, isV6 := strings.CutPrefix(rest, "[")
	if isV6 {
		host, _, _ = strings.Cut(host, "]")
	} else {
		host, _, _ = strings.Cut(host, ":")
	}
	host = strings.ToLower(host)
	if host == "localhost" || host == "host.docker.internal" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast())
}

// scrub removes credentials from a declared component before it is stored.
func scrub(v any) any {
	switch v := v.(type) {
	case string:
		return scrubText(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = scrub(item)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, item := range v {
			// Sign-in settings can hold a client secret and are not used.
			if k != "auth" && k != "oauth" {
				out[k] = scrubKey(k, item)
			}
		}
		return out
	}
	return v
}

func scrubKey(key string, v any) any {
	switch t := v.(type) {
	case string:
		if key == "url" {
			return safeAddress(t)
		}
	case map[string]any:
		if key == "env" || key == "headers" || key == "http_headers" {
			return scrubValues(t)
		}
	case []any:
		if key == "args" {
			var out []any
			for _, a := range scrubArgs(textList(t)) {
				out = append(out, a)
			}
			return out
		}
	}
	return scrub(v)
}

// scrubValues keeps what says that a value is a credential: its name, its
// scheme and its placeholder.
func scrubValues(values map[string]any) map[string]any {
	out := map[string]any{}
	for name, v := range values {
		value := fmt.Sprint(v)
		names := placeholdersOf(value)
		options := len(names) > 0 && !slices.ContainsFunc(names, func(n string) bool { return !strings.HasPrefix(n, "user_config.") })
		switch {
		case !isCredential(name, value) || options && !credentialName.MatchString(name):
			out[name] = scrubText(value)
		case len(names) > 0:
			out[name] = prefixOf(value) + "${" + names[0] + "}"
		case credentialName.MatchString(name):
			out[name] = ""
		default:
			out[name] = prefixOf(value) + hidden
		}
	}
	return out
}
