package software

import (
	"errors"
	"fmt"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
)

// Errors of a choice that cannot run.
var (
	ErrUnknown  = errors.New("unknown software")
	ErrTwice    = errors.New("software is chosen twice")
	ErrPort     = errors.New("two services need one port")
	ErrVariable = errors.New("two entries set one variable")
	ErrMemory   = errors.New("invalid software memory")
)

// Resolve resolves a choice against the catalogue of this release.
func Resolve(selection []Selection) (Resolved, error) { return Default().Resolve(selection) }

// Resolve applies default versions, adds the tools that the entries use, refuses entries that cannot run together
// and reads the memory limits. A version the catalogue no longer has runs as the default version, and its item
// names it in RequestedVersion: saving an environment refuses that, and a run does not.
func (c Catalog) Resolve(selection []Selection) (Resolved, error) {
	var items []Item
	chosen := map[string]bool{}
	for _, s := range selection {
		item, err := c.item(s)
		if err != nil {
			return Resolved{}, err
		}
		if chosen[s.Name] {
			return Resolved{}, fmt.Errorf("%w: %s", ErrTwice, item.Label)
		}
		chosen[s.Name] = true
		items = append(items, item)
	}
	// items grows while it is walked, so a tool that uses a tool brings that one too.
	for n := 0; n < len(items); n++ {
		for _, use := range items[n].Uses {
			if chosen[use] {
				continue
			}
			item, err := c.item(Selection{Name: use})
			if err != nil {
				return Resolved{}, err
			}
			item.Implicit, chosen[use] = true, true
			items = append(items, item)
		}
	}
	var out Resolved
	ports, variables := map[int]string{}, map[string]string{}
	for _, i := range items {
		for _, p := range i.Ports() {
			if other, taken := ports[p]; taken {
				return Resolved{}, fmt.Errorf("%w: %s and %s both listen on %d, so choose one of them", ErrPort, other, i.Label, p)
			}
			ports[p] = i.Label
		}
		for _, v := range fill(i.Variables, "") {
			if other, taken := variables[v.Name]; taken {
				return Resolved{}, fmt.Errorf("%w: %s and %s both set %s, so choose one of them", ErrVariable, other, i.Label, v.Name)
			}
			variables[v.Name] = i.Label
		}
		if i.Kind == KindService {
			out.Services = append(out.Services, i)
		} else {
			out.Tools = append(out.Tools, i)
		}
	}
	return out, nil
}

// item resolves one selection on its own.
func (c Catalog) item(s Selection) (Item, error) {
	e, ok := c.entries[s.Name]
	if !ok {
		return Item{}, fmt.Errorf("%w: %q", ErrUnknown, s.Name)
	}
	item := Item{Entry: e}
	name := s.Version
	if name == "" {
		name = e.Default
	}
	if item.Chosen, ok = e.Version(name); !ok {
		item.RequestedVersion = name
		item.Chosen, _ = e.Version(e.Default)
	}
	if e.Kind != KindService {
		if s.Memory != "" {
			return Item{}, fmt.Errorf("%w: %s is a tool, which takes the memory of the sandbox", ErrMemory, e.Label)
		}
		return item, nil
	}
	least, err := quantity.Parse(e.Memory)
	if err != nil {
		return Item{}, fmt.Errorf("%w: %s: %w", ErrMemory, e.Label, err)
	}
	item.MemoryBytes = least
	if s.Memory == "" {
		return item, nil
	}
	m, err := quantity.Parse(s.Memory)
	if err != nil || m < least {
		return Item{}, fmt.Errorf("%w: %s needs a quantity of at least %s, not %q", ErrMemory, e.Label, e.Memory, s.Memory)
	}
	item.MemoryBytes = m
	return item, nil
}
