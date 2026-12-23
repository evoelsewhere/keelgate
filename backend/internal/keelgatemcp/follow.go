package keelgatemcp

import (
	"sync"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Follow returns the server for the product name of the moment. It is built again when the name changes, since the
// name is in what the server reports and in its tool descriptions.
func Follow(b Backends, jc *keelgatejson.Client, brand productNamer) func() *sdk.Server {
	var (
		mu     sync.Mutex
		name   string
		server *sdk.Server
	)
	return func() *sdk.Server {
		mu.Lock()
		defer mu.Unlock()
		if current := brand.ProductName(); server == nil || current != name {
			name, server = current, NewServer(b, jc, fixedName(current))
		}
		return server
	}
}

// fixedName is a product name that does not change while a server is built.
type fixedName string

// ProductName implements productNamer.
func (n fixedName) ProductName() string { return string(n) }
