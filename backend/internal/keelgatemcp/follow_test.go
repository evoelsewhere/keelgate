package keelgatemcp

import (
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

type renamed struct{ name string }

func (r *renamed) ProductName() string { return r.name }

// The same server is served until the product is renamed.
func TestFollow(t *testing.T) {
	brand := &renamed{name: "Acme"}
	server := Follow(Backends{}, keelgatejson.NewClient(logging.NewLogger()), brand)
	first := server()
	if server() != first {
		t.Error("a server was built again without a rename")
	}
	brand.name = "Other"
	if server() == first {
		t.Error("a rename built no new server")
	}
}
