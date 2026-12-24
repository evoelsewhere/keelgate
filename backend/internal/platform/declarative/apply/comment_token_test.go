package apply_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

const (
	commentToken     = "marker-comment-token"
	declaredTokenRef = "example.github-example-org.comment.key"
)

// writeIntegration writes the example's integration with a comment token, and with its Secret key when held.
func writeIntegration(t *testing.T, dir string, declared, held bool) {
	t.Helper()
	raw := strings.ReplaceAll(readFile(t, filepath.Join(exampleDir, "integration.yaml")), "\r\n", "\n")
	if held {
		raw = strings.Replace(raw, "stringData:\n", "stringData:\n  comment-token: "+commentToken+"\n", 1)
	}
	if declared {
		raw = strings.Replace(raw, "  tools:\n", "    commentTokenRef: {name: github-example-org, key: comment-token}\n  tools:\n", 1)
	}
	if err := os.WriteFile(filepath.Join(dir, "integration.yaml"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestIntegration_CommentToken(t *testing.T) {
	b := newBoth(t)
	dir := t.TempDir()
	copyDir(t, exampleDir, dir)
	tokenFile := filepath.Join(b.out, apply.ConnectionSecretsDir, declaredTokenRef)
	ref := func() any { return b.entries(t, connectionsPath)["github-example-org"]["comment_token_ref"] }

	if rep := b.apply(t, dir); !rep.OK() || ref() != nil {
		t.Fatalf("without a token: ref = %v, %s", ref(), rep.Summary())
	}

	writeIntegration(t, dir, true, true)
	rep := b.apply(t, dir)
	if !rep.OK() || ref() != declaredTokenRef || readFile(t, tokenFile) != commentToken {
		t.Fatalf("with a token: ref = %v, %s", ref(), rep.Summary())
	}
	if strings.Contains(b.registries(t)+rep.Summary(), commentToken) {
		t.Error("a registry file or the report holds the token")
	}

	// A Secret that lost the key keeps the token in service and says so.
	writeIntegration(t, dir, true, false)
	rep = b.apply(t, dir)
	if ref() != declaredTokenRef || readFile(t, tokenFile) != commentToken {
		t.Errorf("a missing key took the token out of service: ref = %v", ref())
	}
	if !strings.Contains(rep.Summary(), "Comment token: Secret github-example-org has no key comment-token.") {
		t.Errorf("the missing key is not reported: %s", rep.Summary())
	}

	writeIntegration(t, dir, false, false)
	if rep = b.apply(t, dir); !rep.OK() || ref() != nil {
		t.Errorf("after the removal: ref = %v, %s", ref(), rep.Summary())
	}
	if _, err := os.Stat(tokenFile); !os.IsNotExist(err) {
		t.Errorf("the removed token stays on disk: %v", err)
	}
}

func TestSync_CommentTokenIsSealed(t *testing.T) {
	b := newBoth(t)
	b.apply(t, exampleDir)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	var spec v1.IntegrationSpec
	if err := json.Unmarshal(res.Spec, &spec); err != nil {
		t.Fatal(err)
	}
	spec.GitHub.CommentTokenRef = &v1.SecretKeyRef{Name: manifest.ConsoleSecretName, Key: "comment-token"}
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	res.Spec = raw
	res.SealedCredentials["comment-token"], err = b.box.Seal(
		secretbox.ConsoleCredentialPlace(res.Kind, res.TenantID, res.Name, "comment-token"), []byte(commentToken))
	if err != nil {
		t.Fatal(err)
	}

	rep := b.sync(t, res)
	if !rep.OK() {
		t.Fatalf("sync: %s", rep.Summary())
	}
	file := "example." + consoleName + ".comment.key"
	if got := b.entries(t, connectionsPath)[consoleName]["comment_token_ref"]; got != file {
		t.Errorf("comment_token_ref = %v", got)
	}
	if got := b.sealedFiles(t)[apply.ConnectionSecretsDir+"/"+file]; got != commentToken {
		t.Error("the sealed file does not hold the token")
	}
	if strings.Contains(readFile(t, filepath.Join(b.out, apply.ConnectionSecretsDir, file))+b.registries(t)+rep.Summary(), commentToken) {
		t.Error("the token is readable on disk or in the report")
	}
}
