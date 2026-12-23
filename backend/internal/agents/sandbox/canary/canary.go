// Package canary is the command that shows from inside a sandbox that the enforcement proxy lets it reach a host. The
// session-manager runs it before it hands a sandbox to the agent, and keelgate-agents before a setup script.
package canary

import "regexp"

// HostPattern admits a hostname with an optional port, which is all Command interpolates into a shell string.
var HostPattern = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)

// Command succeeds once host can be reached, and reports whether host can be probed. Any answer but a gateway error
// (502 to 504) or no answer at all passes: the path works, whatever the upstream says.
func Command(host string) (string, bool) {
	if !HostPattern.MatchString(host) {
		return "", false
	}
	return `code=$(curl -s --max-time 8 -o /dev/null -w '%{http_code}' https://` + host + `/); case "$code" in 000|502|503|504) exit 1;; esac`, true
}
