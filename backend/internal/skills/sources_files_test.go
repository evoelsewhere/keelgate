package skills

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// A file of a preview comes from what was read into the draft, not from GitHub again.
func TestSources_DraftFile(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/ours", "main", map[string]string{"skills/a/SKILL.md": importedMD("a", "v1"), "skills/a/run.sh": "echo v1"})
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/ours"})
	if err != nil {
		t.Fatal(err)
	}
	f.repos.push("acme/ours", "main", map[string]string{"skills/a/SKILL.md": importedMD("a", "v2"), "skills/a/run.sh": "echo v2"})
	f.repos.down = true
	plugin, skill := d.Plugins[0].Name, d.Plugins[0].Skills[0].Path

	got, err := f.sources.GetDraftFile(t.Context(), "t1", alice, d.ID, plugin, skill, "run.sh")
	if err != nil || got != (SkillFileContent{Path: "run.sh", Content: "echo v1"}) {
		t.Fatalf("file = %+v %v", got, err)
	}
	for _, unlisted := range [][3]string{
		{"other", skill, "run.sh"},
		{plugin, "skills/b", "run.sh"},
		{plugin, skill, "../run.sh"},
		{plugin, skill, "skills/a/run.sh"},
		{plugin, skill, d.Plugins[0].Skills[0].Path},
		{plugin, skill, ""},
	} {
		if _, err := f.sources.GetDraftFile(t.Context(), "t1", alice, d.ID, unlisted[0], unlisted[1], unlisted[2]); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("%q = %v", unlisted, err)
		}
	}

	f.sources.limits.BytesPerFile = 3
	if _, err := f.sources.GetDraftFile(t.Context(), "t1", alice, d.ID, plugin, skill, "run.sh"); !errors.Is(err, source.ErrTooLarge) {
		t.Errorf("over bytesPerFile = %v", err)
	}
}

func TestSourceAPI_DraftFile(t *testing.T) {
	f := newSourceFixture(t)
	signer := newTestSigner(t)
	c := NewSourceController(discard(), f.sources, f.skills, signer.verifier, &fakeEvaluator{allow: true}, noBlocklist{})
	server := api.NewAPI(context.Background(), discard()).Server(context.Background(), 0, "/", nil, c)
	f.repos.push("acme/ours", "main", map[string]string{"skills/a/SKILL.md": importedMD("a", "x"), "skills/a/ref/r.md": "<b>r</b>"})
	// The signed tokens of the tests are those of "caller".
	owner := Actor{ID: "caller"}
	d, err := f.sources.CreateDraft(t.Context(), "t1", owner, CreateDraftRequest{Address: "acme/ours"})
	if err != nil {
		t.Fatal(err)
	}
	hers, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/ours"})
	if err != nil {
		t.Fatal(err)
	}
	get := func(tenant, id, file string) *httptest.ResponseRecorder {
		q := url.Values{"skill": {d.Plugins[0].Skills[0].Path}, "file": {file}}
		r := httptest.NewRequest(http.MethodGet, "/v1/skill-drafts/"+id+"/plugins/"+url.PathEscape(d.Plugins[0].Name)+"/file?"+q.Encode(), nil)
		claims := token.KeelgateClaims{TenantID: tenant, PrincipalType: token.PrincipalTypeHuman}
		r.Header.Set("Authorization", "Bearer "+signer.sign(claims))
		rr := httptest.NewRecorder()
		server.Handler.ServeHTTP(rr, r)
		return rr
	}

	rr := get("t1", d.ID, "ref/r.md")
	var got SkillFileContent
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK || got.Content != "<b>r</b>" {
		t.Fatalf("file = %d %s", rr.Code, rr.Body)
	}
	for name, res := range map[string]*httptest.ResponseRecorder{
		"another person": get("t1", hers.ID, "ref/r.md"),
		"another tenant": get("t2", d.ID, "ref/r.md"),
		"unlisted":       get("t1", d.ID, "ref/none.md"),
	} {
		if res.Code != http.StatusNotFound {
			t.Errorf("%s = %d %s", name, res.Code, res.Body)
		}
	}
	f.sources.limits.BytesPerFile = 3
	if rr = get("t1", d.ID, "ref/r.md"); rr.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("over bytesPerFile = %d %s", rr.Code, rr.Body)
	}
	stored := f.store.drafts[d.ID]
	stored.ExpiresAt = time.Now().Add(-time.Minute)
	f.store.drafts[d.ID] = stored
	if rr = get("t1", d.ID, "ref/r.md"); rr.Code != http.StatusNotFound {
		t.Errorf("expired draft = %d %s", rr.Code, rr.Body)
	}
}

// The console's links start at the GitHub that is read, which may be GitHub
// Enterprise Server.
func TestSources_GitHubWebURL(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.web = "https://ghe.example.test"
	f.repos.push("acme/ours", "main", map[string]string{"skills/a/SKILL.md": importedMD("a", "x")})
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/ours"})
	if err != nil || d.GitHubWebURL != f.repos.web {
		t.Fatalf("draft = %q %v", d.GitHubWebURL, err)
	}
	if d, err = f.sources.GetDraft(t.Context(), "t1", alice, d.ID); err != nil || d.GitHubWebURL != f.repos.web {
		t.Errorf("read draft = %q %v", d.GitHubWebURL, err)
	}
	out, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{})
	if err != nil || out.Source.GitHubWebURL != f.repos.web {
		t.Errorf("source = %q %v", out.Source.GitHubWebURL, err)
	}
	f.declared["t1"] = []*Marketplace{{TenantID: "t1"}}
	f.declared["t1"][0].Slug = "declared"
	list, err := f.sources.List(t.Context(), "t1")
	if err != nil || len(list.Sources) != 2 || list.Sources[0].GitHubWebURL != f.repos.web || list.Sources[1].GitHubWebURL != f.repos.web {
		t.Errorf("list = %+v %v", list, err)
	}
}
