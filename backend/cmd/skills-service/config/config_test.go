package skillsconfig_test

import (
	"strings"
	"testing"

	sc "github.com/evoelsewhere/keelgate/backend/cmd/skills-service/config"
)

func TestValidate(t *testing.T) {
	for _, tc := range []struct {
		cache, failure int
		wantErr        string
	}{
		{600, 60, ""},
		{0, 60, "checkIntervalSecs"},
		{-1, 60, "checkIntervalSecs"},
		{600, 0, "failureTTLSecs"},
		{600, -5, "failureTTLSecs"},
	} {
		var c sc.Config
		c.Marketplace.CheckIntervalSecs, c.Marketplace.FailureTTLSecs = tc.cache, tc.failure
		err := c.Validate()
		if (err == nil) != (tc.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("Validate(%d, %d) = %v, want %q", tc.cache, tc.failure, err, tc.wantErr)
		}
	}
	limits := sc.Current.Marketplace.Limits
	if limits.BytesPerFile != 4<<20 || limits.FilesPerPlugin != 2000 || limits.BytesPerPlugin != 16<<20 || sc.Current.Skills.RunSkillBytes != 32<<20 {
		t.Errorf("limits = %+v, run %d", limits, sc.Current.Skills.RunSkillBytes)
	}
	if err := sc.Current.Validate(); err != nil {
		t.Errorf("base.yaml does not validate: %v", err)
	}
}
