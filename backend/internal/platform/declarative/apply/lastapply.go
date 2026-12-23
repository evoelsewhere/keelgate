package apply

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// A run that does not find a Secret must not take working items out of service: a secrets directory that was not mounted
// looks the same as a Secret that is gone. An item whose Secret is missing keeps the entry and the credential the last
// apply wrote, as long as the rest of its declaration is unchanged. With another host or adapter it is refused, so an
// old credential never goes to a new destination. Deleting the declaration, or taking the label off the Secret,
// withdraws the item.

// readLast reads the entries the last apply wrote to a registry file. A missing or unreadable file has none.
func readLast[T any](rn *run, rel string) T {
	var out T
	if rn.r.opts.OutDir == "" {
		return out
	}
	data, err := os.ReadFile(filepath.Join(rn.r.opts.OutDir, rel))
	if err != nil {
		return out
	}
	if err := json.Unmarshal(data, &out); err != nil {
		var none T
		return none
	}
	return out
}

// lastSecret returns the credential the last run of this origin wrote, or nil.
// A console run opens its seal, and a file run never returns a sealed file.
func (rn *run) lastSecret(dir, name string) []byte {
	if rn.r.opts.OutDir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(rn.r.opts.OutDir, dir, name))
	if err != nil || !rn.ownsSecret(data) {
		return nil
	}
	if !rn.console() {
		return data
	}
	plain, err := rn.r.opts.Box.Open(secretbox.RegistryFilePlace(dir, name), string(data))
	if err != nil {
		return nil
	}
	return plain
}

// holdsEntry reports whether last has an entry equal to e.
func holdsEntry[T any](last []T, e T) bool {
	want := mustJSON(e)
	for _, l := range last {
		if bytes.Equal(mustJSON(l), want) {
			return true
		}
	}
	return false
}

// keep reports an item that stays in service as the last apply left it, for the problem given.
func (rn *run) keep(res *manifest.Resource, problem string) {
	rn.report.Outcomes = append(rn.report.Outcomes, Outcome{
		Kind: res.Kind, Tenant: res.Tenant, Name: res.Name, Status: StatusPending, Message: keptMessage(problem),
	})
}

func keptMessage(problem string) string {
	return fmt.Sprintf("%s The version of the last apply stays in service.", problem)
}

// trimLineBreak removes the one line break that an editor or echo puts at the
// end of a Secret's file. Other white space is part of the value.
func trimLineBreak(v []byte) []byte {
	return bytes.TrimSuffix(bytes.TrimSuffix(v, []byte("\n")), []byte("\r"))
}
