package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// A folder upload keeps its paths through the form, is accepted and downloads.
func TestSourceAPI_UploadAcceptDownload(t *testing.T) {
	f := newSourceFixture(t)
	signer := newTestSigner(t)
	c := NewSourceController(discard(), f.sources, f.skills, signer.verifier, &fakeEvaluator{allow: true}, noBlocklist{})
	server := api.NewAPI(context.Background(), discard()).Server(context.Background(), 0, "/", nil, c)
	bearer := signer.sign(token.KeelgateClaims{TenantID: "t1", PrincipalType: token.PrincipalTypeHuman})
	call := func(method, target, contentType string, body *bytes.Buffer) *httptest.ResponseRecorder {
		if body == nil {
			body = &bytes.Buffer{}
		}
		r := httptest.NewRequest(method, "/v1"+target, body)
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set("Content-Type", contentType)
		rr := httptest.NewRecorder()
		server.Handler.ServeHTTP(rr, r)
		return rr
	}

	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	for name, content := range map[string]string{"mine/a/SKILL.md": importedMD("a", "x"), "mine/a/ref/r.md": "r"} {
		part, err := w.CreateFormFile("files", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte(content))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	rr := call(http.MethodPost, "/skill-uploads", w.FormDataContentType(), &form)
	var d DraftView
	if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated {
		t.Fatalf("upload = %d %s", rr.Code, rr.Body)
	}
	if got := d.Plugins[0].Skills[0]; got.Path != "a" || len(got.Files) != 2 || got.Files[1].Path != "ref/r.md" {
		t.Fatalf("skill = %+v", got)
	}
	rr = call(http.MethodPost, "/skill-drafts/"+d.ID+"/accept", "application/json", bytes.NewBufferString(`{}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("accept = %d %s", rr.Code, rr.Body)
	}
	rr = call(http.MethodGet, "/skill-sources/uploads/archive/a", "", nil)
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "application/zip" || !strings.Contains(rr.Header().Get("Content-Disposition"), "a.zip") {
		t.Errorf("download = %d %v", rr.Code, rr.Header())
	}
	if rr = call(http.MethodPost, "/skill-uploads", "application/json", bytes.NewBufferString(`{}`)); rr.Code != http.StatusBadRequest {
		t.Errorf("not a form = %d", rr.Code)
	}
}
