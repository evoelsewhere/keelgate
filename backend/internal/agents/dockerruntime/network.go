package dockerruntime

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Network errors.
var (
	// ErrNoSubnet reports a subnet pool with no free subnet left for a new tenant.
	ErrNoSubnet = errors.New("no free subnet left in the tenant subnet pool")
	// ErrNoAddress reports a tenant subnet with no free instance address left.
	ErrNoAddress = errors.New("no free address left on the tenant network")
)

// NetworkName is the name of the tenant's internal network.
func (d *Driver) NetworkName(tenantID string) string { return d.cfg.NetworkPrefix + tenantID }

// tenantNetwork returns the tenant's network, creating it with the next free subnet and attaching the control
// containers when it does not exist. The network is `internal: true`, so the engine gives it no gateway and no NAT.
func (d *Driver) tenantNetwork(ctx context.Context, tenantID string) (Network, error) {
	d.mu.Lock()
	if n, ok := d.nets[tenantID]; ok {
		d.mu.Unlock()
		return n, nil
	}
	d.mu.Unlock()

	d.netMu.Lock()
	defer d.netMu.Unlock()
	d.mu.Lock()
	if n, ok := d.nets[tenantID]; ok {
		d.mu.Unlock()
		return n, nil
	}
	d.mu.Unlock()

	name := d.NetworkName(tenantID)
	all, err := d.engine.ListNetworks(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return Network{}, fmt.Errorf("list tenant networks: %w", err)
	}
	var net Network
	for _, n := range all {
		if n.Name == name {
			net = n
		}
	}
	if net.Name == "" {
		subnet, subnetErr := d.freeSubnet(all)
		if subnetErr != nil {
			return Network{}, subnetErr
		}
		net, err = d.engine.EnsureNetwork(ctx, NetworkSpec{
			Name: name, Subnet: subnet, Gateway: hostAddr(subnet, 1), Internal: true,
			Labels: map[string]string{LabelManaged: "true", LabelTenant: tenantID},
		})
		if err != nil {
			return Network{}, fmt.Errorf("create tenant network %s: %w", name, err)
		}
	}
	if !net.Internal {
		return Network{}, fmt.Errorf("%w: network %s exists and is not internal", ErrNetworkNotInternal, name)
	}
	if err = ensureTenantCA(d.cfg.TenantCADir, tenantID); err != nil {
		return Network{}, fmt.Errorf("tenant CA: %w", err)
	}
	if err = d.attachControl(ctx, net); err != nil {
		return Network{}, err
	}
	// The proxy denies a source address it cannot tie to a tenant network, so the table is current before the network is used.
	if err = d.SyncNetworkTable(ctx); err != nil {
		return Network{}, err
	}
	d.mu.Lock()
	d.nets[tenantID] = net
	d.mu.Unlock()
	return net, nil
}

// ErrTenantBusy refuses to remove a tenant that still has agent instances, sandboxes or a pool being filled.
var ErrTenantBusy = errors.New("the tenant still has running instances")

// Tenants lists the tenants that have a network, in order.
func (d *Driver) Tenants(ctx context.Context) ([]string, error) {
	all, err := d.engine.ListNetworks(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return nil, fmt.Errorf("list tenant networks: %w", err)
	}
	var out []string
	for _, n := range all {
		if t := n.Labels[LabelTenant]; t != "" && n.Name == d.NetworkName(t) {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out, nil
}

// RemoveTenant removes the tenant's idle pool, its network and its CA. It refuses with ErrTenantBusy while the tenant has
// an agent instance or a sandbox, whose removal belongs to the agent and the run. A missing tenant is not an error.
func (d *Driver) RemoveTenant(ctx context.Context, tenantID string) error {
	d.mu.Lock()
	filling := d.filling[tenantID]
	d.mu.Unlock()
	if filling {
		return fmt.Errorf("%w: its pool is being filled", ErrTenantBusy)
	}
	recs, err := d.reg.List(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("list instances: %w", err)
	}
	for _, r := range recs {
		if r.Kind != KindPool {
			return fmt.Errorf("%w: %s %s", ErrTenantBusy, r.Kind, r.ID)
		}
	}
	for _, r := range recs {
		// A failure leaves the instance attached, and the network removal below refuses.
		_ = d.removeNow(ctx, r, 0)
	}

	// A service whose sandbox is gone holds no row, so the check above does not see it.
	if err = d.sweepServices(ctx, tenantID); err != nil {
		return err
	}

	if err = d.removeTenantSetups(ctx, tenantID); err != nil {
		return err
	}

	return d.removeTenantNetwork(ctx, tenantID)
}

// removeTenantNetwork removes the tenant's network, with what keeps it, and its CA.
func (d *Driver) removeTenantNetwork(ctx context.Context, tenantID string) error {
	d.netMu.Lock()
	defer d.netMu.Unlock()
	all, err := d.engine.ListNetworks(ctx, map[string]string{LabelManaged: "true", LabelTenant: tenantID})
	if err != nil {
		return fmt.Errorf("list tenant networks: %w", err)
	}
	name := d.NetworkName(tenantID)
	for _, n := range all {
		if n.Name != name {
			continue
		}
		for _, a := range d.cfg.Control {
			if a.Container == "" {
				continue
			}
			if err = d.engine.DisconnectNetwork(ctx, name, a.Container); err != nil {
				return fmt.Errorf("detach %s from %s: %w", a.Container, name, err)
			}
		}
		if err = d.engine.RemoveNetwork(ctx, name); err != nil && !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("remove tenant network %s: %w", name, err)
		}
	}
	d.mu.Lock()
	delete(d.nets, tenantID)
	delete(d.waits, tenantID)
	d.mu.Unlock()
	if err = d.SyncNetworkTable(ctx); err != nil {
		return err
	}
	return removeTenantCA(d.cfg.TenantCADir, tenantID)
}

// ErrNetworkNotInternal refuses a tenant network that has a route out, which would let an agent bypass the proxy.
var ErrNetworkNotInternal = errors.New("tenant network is not internal")

// attachControl attaches keelgate-agents and the proxy to the network at their fixed addresses.
func (d *Driver) attachControl(ctx context.Context, net Network) error {
	for _, a := range d.cfg.Control {
		if a.Container == "" {
			continue
		}
		if err := d.attach(ctx, net, a); err != nil {
			return err
		}
	}
	return nil
}

// attach attaches one control container to the network at its fixed address.
func (d *Driver) attach(ctx context.Context, net Network, a ControlAttachment) error {
	ep := Endpoint{Addr: hostAddr(net.Subnet, a.Host), Aliases: slices.Clone(a.Aliases)}
	if err := d.engine.ConnectNetwork(ctx, net.Name, a.Container, ep); err != nil {
		return fmt.Errorf("attach %s to %s: %w", a.Container, net.Name, err)
	}
	return nil
}

// freeSubnet picks the first subnet of the pool that no keelgate network uses.
func (d *Driver) freeSubnet(existing []Network) (netip.Prefix, error) {
	size := uint(32 - d.cfg.SubnetBits)
	base := d.cfg.SubnetPool.Masked().Addr()
	count := 1 << (d.cfg.SubnetBits - d.cfg.SubnetPool.Bits())
	for i := range count {
		candidate := netip.PrefixFrom(addOffset(base, i<<size), d.cfg.SubnetBits)
		if !slices.ContainsFunc(existing, func(n Network) bool { return n.Subnet.Overlaps(candidate) }) {
			return candidate, nil
		}
	}
	return netip.Prefix{}, ErrNoSubnet
}

// freeAddr picks the lowest instance address of the network that no instance holds. taken lists the addresses
// the registry and the engine report.
func freeAddr(subnet netip.Prefix, taken map[netip.Addr]bool) (netip.Addr, error) {
	size := 1 << (32 - subnet.Bits())
	// The last address of the subnet is the broadcast address.
	for off := InstanceBase; off < size-1; off++ {
		a := hostAddr(subnet, off)
		if !taken[a] {
			return a, nil
		}
	}
	return netip.Addr{}, ErrNoAddress
}

// hostAddr is the address at offset from the subnet's first address.
func hostAddr(subnet netip.Prefix, offset int) netip.Addr {
	return addOffset(subnet.Masked().Addr(), offset)
}

// addOffset adds n to an IPv4 address. It returns the zero address when the sum is not an IPv4 address.
func addOffset(a netip.Addr, n int) netip.Addr {
	b := a.As4()
	sum := int64(binary.BigEndian.Uint32(b[:])) + int64(n)
	if sum < 0 || sum > math.MaxUint32 {
		return netip.Addr{}
	}
	binary.BigEndian.PutUint32(b[:], uint32(sum))
	return netip.AddrFrom4(b)
}

// takenAddrs gathers the addresses the registry holds for the tenant and the engine reports on its network.
func (d *Driver) takenAddrs(ctx context.Context, tenantID string, net Network) (map[netip.Addr]bool, error) {
	taken := map[netip.Addr]bool{}
	recs, err := d.reg.List(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list tenant instances: %w", err)
	}
	for _, r := range recs {
		taken[r.Addr] = true
	}
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true", LabelTenant: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list tenant containers: %w", err)
	}
	for _, c := range infos {
		if a, ok := c.Addrs[net.Name]; ok {
			taken[a] = true
		}
	}
	return taken, nil
}

// tenantNetworksFile is the table the enforcement proxy reads to tell which tenant's network a source address belongs to.
type tenantNetworksFile struct {
	Networks []tenantNetworkEntry `json:"networks"`
}

type tenantNetworkEntry struct {
	Tenant string `json:"tenant"`
	Subnet string `json:"subnet"`
}

// SyncNetworkTable rewrites the tenant network table from the engine's networks, so it follows every creation and every
// removal. Nothing is written when the content did not change. The write is atomic: the proxy rereads the file within
// seconds and never sees a half-written table. With no TenantNetworksPath configured it does nothing.
func (d *Driver) SyncNetworkTable(ctx context.Context) error {
	if d.cfg.TenantNetworksPath == "" {
		return nil
	}
	all, err := d.engine.ListNetworks(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return fmt.Errorf("list tenant networks: %w", err)
	}
	table := tenantNetworksFile{Networks: []tenantNetworkEntry{}}
	for _, n := range all {
		if tenant := n.Labels[LabelTenant]; tenant != "" && n.Subnet.IsValid() {
			table.Networks = append(table.Networks, tenantNetworkEntry{Tenant: tenant, Subnet: n.Subnet.String()})
		}
	}
	slices.SortFunc(table.Networks, func(a, b tenantNetworkEntry) int { return strings.Compare(a.Tenant, b.Tenant) })
	body, err := json.MarshalIndent(table, "", "  ")
	if err != nil {
		return fmt.Errorf("encode tenant network table: %w", err)
	}
	d.tableMu.Lock()
	defer d.tableMu.Unlock()
	if bytes.Equal(body, d.lastTable) {
		return nil
	}
	if err = writeFileAtomic(d.cfg.TenantNetworksPath, body); err != nil {
		return fmt.Errorf("write tenant network table: %w", err)
	}
	d.lastTable = body
	return nil
}

// writeFileAtomic writes body to a temporary file beside path and renames it over path.
func writeFileAtomic(path string, body []byte) error { return writeFileAtomicMode(path, body, 0o644) }

// writeFileAtomicMode writes body with the given permissions to a temporary file beside path and renames it over path.
func writeFileAtomicMode(path string, body []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- the enforcement proxy reads the directory as another user
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tenant-networks-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err = tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
