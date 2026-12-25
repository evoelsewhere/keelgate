package sessionmanager

import (
	"os"
	"regexp"
	"testing"
)

// The container runs ./keelgate, and harness children orphaned when a harness is killed reparent to
// PID 1. Only an init reaps them, so the image must run keelgate under tini or zombies pile up.
func TestSessionManagerImageRunsUnderTini(t *testing.T) {
	data, err := os.ReadFile("../../../Dockerfile.session-manager")
	if err != nil {
		t.Fatalf("read Dockerfile.session-manager: %v", err)
	}
	if !regexp.MustCompile(`(?m)^RUN apk add [^\n]*\btini\b`).Match(data) {
		t.Error("Dockerfile.session-manager runtime stage must apk add tini")
	}
	if !regexp.MustCompile(`(?m)^ENTRYPOINT \["/sbin/tini", "--"\]$`).Match(data) {
		t.Error(`Dockerfile.session-manager must set ENTRYPOINT ["/sbin/tini", "--"] (without -g, so signals reach only ./keelgate)`)
	}
	if !regexp.MustCompile(`(?m)^CMD \["\./keelgate"\]$`).Match(data) {
		t.Error(`Dockerfile.session-manager must keep CMD ["./keelgate"]`)
	}
}

// Codex reads its managed requirements from /etc/codex/requirements.toml: the
// only place that can turn unified exec off, and the catalog they name.
func TestSessionManagerImageShipsCodexConfig(t *testing.T) {
	data, err := os.ReadFile("../../../Dockerfile.session-manager")
	if err != nil {
		t.Fatalf("read Dockerfile.session-manager: %v", err)
	}
	for _, want := range []string{
		`(?m)^COPY cmd/session-manager/agent-clis/codex-requirements\.toml /etc/codex/requirements\.toml$`,
		`(?m)^COPY --from=codex /out/models\.json /etc/codex/models\.json$`,
	} {
		if !regexp.MustCompile(want).Match(data) {
			t.Errorf("Dockerfile.session-manager lacks %s", want)
		}
	}
	req, err := os.ReadFile("../../../cmd/session-manager/agent-clis/codex-requirements.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`(?m)^model_catalog_json = "/etc/codex/models\.json"$`, `(?m)^\[features\]\nunified_exec = false$`} {
		if !regexp.MustCompile(want).Match(req) {
			t.Errorf("codex-requirements.toml lacks %s:\n%s", want, req)
		}
	}
}

// keelgate-session-runner and the Evo profile start evo-keelgate by name, so the
// image must hold it, from a download checked by its digest.
func TestSessionManagerImageShipsEvo(t *testing.T) {
	data, err := os.ReadFile("../../../Dockerfile.session-manager")
	if err != nil {
		t.Fatalf("read Dockerfile.session-manager: %v", err)
	}
	for _, want := range []string{
		`(?m)^COPY --from=evo /out/evo-keelgate /usr/local/bin/` + evoBinary + `$`,
		`(?m)^    echo "\$\{sha\}  /tmp/\$\{tgz\}" \| sha256sum -c && \\$`,
	} {
		if !regexp.MustCompile(want).Match(data) {
			t.Errorf("Dockerfile.session-manager lacks %s", want)
		}
	}
}
