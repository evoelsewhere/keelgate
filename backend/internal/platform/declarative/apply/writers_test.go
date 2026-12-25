package apply_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// The gateways take what a complete list leaves out from every grant. So a list
// is complete only once both writers put their entries into this very file.
func TestTwoWriters_AListIsCompleteOnceBothWroteIt(t *testing.T) {
	const (
		applied = iota
		appliedNothing
		synced
		lostLists
		lostNames
		brokenNames
	)
	for _, tc := range []struct {
		name     string
		steps    []int
		complete bool
	}{
		{"keelgate apply alone", []int{applied, applied}, false},
		{"both", []int{applied, synced}, true},
		{"both, then keelgate apply again", []int{applied, synced, applied}, true},
		{"config-sync before the first apply", []int{synced, applied}, false},
		{"config-sync while no tenant is declared", []int{appliedNothing, synced, applied}, false},
		{"config-sync again once a tenant is declared", []int{appliedNothing, synced, applied, synced}, true},
		{"the lists are lost, keelgate apply writes them", []int{applied, synced, lostLists, applied}, false},
		{"the lists are lost, config-sync writes them", []int{applied, synced, lostLists, synced, synced}, false},
		{"the lists are lost, both write them", []int{applied, synced, lostLists, synced, applied}, true},
		{"an earlier version's, until config-sync runs", []int{applied, synced, lostNames, applied}, false},
		{"an earlier version's, config-sync runs", []int{applied, synced, lostNames, synced}, true},
		{"an earlier version's, both run", []int{applied, synced, lostNames, applied, synced}, true},
		{"the names cannot be read, config-sync runs", []int{applied, synced, brokenNames, synced}, false},
		{"the names cannot be read, both run", []int{applied, synced, brokenNames, synced, applied}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBoth(t)
			lists := []string{filepath.Join(b.out, connectionsPath), filepath.Join(b.out, serversPath)}
			each := func(do func(list string) error) {
				for _, list := range lists {
					if err := do(list); err != nil {
						t.Fatal(err)
					}
				}
			}
			for _, step := range tc.steps {
				switch step {
				case applied:
					b.apply(t, exampleDir)
				case appliedNothing:
					b.apply(t, t.TempDir())
				case synced:
					b.sync(t, consoleItems(t, b.box)...)
				case lostLists:
					each(os.Remove)
				case lostNames:
					each(func(list string) error { return os.Remove(declarative.RegistryWritersFile(list)) })
				case brokenNames:
					each(func(list string) error {
						return os.WriteFile(declarative.RegistryWritersFile(list), []byte("["), 0o600)
					})
				}
			}
			each(func(list string) error {
				if _, complete, err := declarative.ReadRegistryList(list); err != nil || complete != tc.complete {
					t.Errorf("%s: complete = %v, err = %v, want %v", filepath.Base(list), complete, err, tc.complete)
				}
				return nil
			})
		})
	}
}
