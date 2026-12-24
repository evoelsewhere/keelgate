package vertexai

import "testing"

func TestAPIHost(t *testing.T) {
	for location, want := range map[string]string{
		"us-central1": "us-central1-aiplatform.googleapis.com",
		"global":      "aiplatform.googleapis.com",
		"eu":          "aiplatform.eu.rep.googleapis.com",
	} {
		if got := apiHost(location); got != want {
			t.Errorf("apiHost(%q) = %q, want %q", location, got, want)
		}
	}
}
