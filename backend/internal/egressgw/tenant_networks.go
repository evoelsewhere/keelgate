package egressgw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// tenantNetworksPollInterval is how often the table file is checked for a change.
const tenantNetworksPollInterval = 5 * time.Second

// TenantNetworks maps the subnet of each tenant network to its tenant
// (docs/adr/2026-12-15-docker-runtime.md, Decision 2). The proxy holds an
// address on every tenant network, so the address a connection arrived on and
// the address it came from must both lie in one tenant's subnet. That ties
// the source to the network it can only have used, and gives the registry
// lookup the tenant it is keyed by. A connection from anywhere else, such as
// the control network, has no tenant and is denied.
//
// The file is written by keelgate-agents when it creates a tenant network and
// is reread when it changes:
//
//	{"networks": [{"tenant": "acme", "subnet": "10.201.0.0/24"}]}
type TenantNetworks struct {
	path   string
	logger logging.Logger

	mu      sync.RWMutex
	nets    []tenantNet
	modTime time.Time
}

type tenantNet struct {
	tenant string
	prefix netip.Prefix
}

type tenantNetworksFile struct {
	Networks []struct {
		Tenant string `json:"tenant"`
		Subnet string `json:"subnet"`
	} `json:"networks"`
}

// LoadTenantNetworks reads the table at path. A malformed file is an error. A
// missing one is an empty table, which denies every connection until Watch
// finds the file: keelgate-agents writes it, and starts only after the proxy.
func LoadTenantNetworks(path string, logger logging.Logger) (*TenantNetworks, error) {
	n := &TenantNetworks{path: path, logger: logger}
	if err := n.reload(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return n, nil
}

// NewStaticTenantNetworks builds a table from a tenant to subnet map, for
// tests and for a deployment with a fixed set of tenants.
func NewStaticTenantNetworks(subnets map[string]string) (*TenantNetworks, error) {
	n := &TenantNetworks{}
	var nets []tenantNet
	for tenant, subnet := range subnets {
		prefix, err := netip.ParsePrefix(subnet)
		if err != nil {
			return nil, fmt.Errorf("tenant %q subnet %q: %w", tenant, subnet, err)
		}
		nets = append(nets, tenantNet{tenant, prefix.Masked()})
	}
	if err := checkDisjoint(nets); err != nil {
		return nil, err
	}
	n.nets = nets
	return n, nil
}

func checkDisjoint(nets []tenantNet) error {
	for i, a := range nets {
		for _, b := range nets[i+1:] {
			if a.prefix.Overlaps(b.prefix) {
				return fmt.Errorf("tenant networks %s (%s) and %s (%s) overlap", a.tenant, a.prefix, b.tenant, b.prefix)
			}
		}
	}
	return nil
}

func (n *TenantNetworks) reload() error {
	info, err := os.Stat(n.path)
	if err != nil {
		return fmt.Errorf("stat tenant networks: %w", err)
	}
	raw, err := os.ReadFile(n.path)
	if err != nil {
		return fmt.Errorf("read tenant networks: %w", err)
	}
	var parsed tenantNetworksFile
	if err = json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("parse tenant networks: %w", err)
	}
	nets := make([]tenantNet, 0, len(parsed.Networks))
	for _, entry := range parsed.Networks {
		prefix, parseErr := netip.ParsePrefix(entry.Subnet)
		if parseErr != nil || entry.Tenant == "" {
			return fmt.Errorf("tenant networks: bad entry tenant %q subnet %q", entry.Tenant, entry.Subnet)
		}
		nets = append(nets, tenantNet{entry.Tenant, prefix.Masked()})
	}
	// Overlapping subnets would let one tenant's address pass as another's.
	if err = checkDisjoint(nets); err != nil {
		return err
	}
	n.mu.Lock()
	n.nets, n.modTime = nets, info.ModTime()
	n.mu.Unlock()
	return nil
}

// TenantFor returns the tenant whose network carried a connection: local is
// the proxy's address the connection reached, remote the address it came
// from. ok is false unless both lie in the same tenant subnet.
func (n *TenantNetworks) TenantFor(local, remote netip.Addr) (string, bool) {
	local, remote = local.Unmap(), remote.Unmap()
	n.mu.RLock()
	defer n.mu.RUnlock()
	for _, net := range n.nets {
		if net.prefix.Contains(remote) {
			if !net.prefix.Contains(local) {
				return "", false
			}
			return net.tenant, true
		}
	}
	return "", false
}

// Watch reloads the table when the file changes, until ctx is canceled. A
// failed reload keeps the table already loaded and logs the reason.
func (n *TenantNetworks) Watch(ctx context.Context) {
	ticker := time.NewTicker(tenantNetworksPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			info, err := os.Stat(n.path)
			if err != nil {
				continue
			}
			n.mu.RLock()
			unchanged := info.ModTime().Equal(n.modTime)
			n.mu.RUnlock()
			if unchanged {
				continue
			}
			if err = n.reload(); err != nil {
				n.logger.Warn(ctx, "tenant networks reload failed, keeping the loaded table",
					logging.Field{Key: "error", Value: err.Error()})
				continue
			}
			n.logger.Info(ctx, "tenant networks reloaded")
		}
	}
}
