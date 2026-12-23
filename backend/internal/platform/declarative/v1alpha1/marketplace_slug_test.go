package v1alpha1

import (
	"strings"
	"testing"
)

// The console's own pages under /skills would hide a Marketplace of the same name.
func TestSkillMarketplace_ReservedNames(t *testing.T) {
	for _, name := range []string{"bundles", "drafts", "sources"} {
		r := &SkillMarketplace{}
		r.Name = name
		if err := r.Validate(); err == nil || !strings.Contains(err.Error(), "is reserved") {
			t.Errorf("%s = %v", name, err)
		}
	}
}
