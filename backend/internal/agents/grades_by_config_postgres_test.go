package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A Grader's detail has the results of the configurations that ran last on its current version,
// each with its count, and leaves out other statuses, other versions and runs with no configuration.
func TestPostgres_GraderConfigurations(t *testing.T) {
	p := newGradingPG(t)
	ctx := context.Background()
	g, v := p.grader, p.grader.CurrentVersion
	base := time.Now().UTC().Truncate(time.Second).Add(-100 * time.Hour)
	at := func(i int) time.Time { return base.Add(time.Duration(i) * time.Hour) }
	grade := func(version, digest string, hour int, status, verdict string) {
		t.Helper()
		runID := p.writeGrade(t, g, version, "", at(hour), at(hour), status, verdict, nil)
		if _, err := p.r.pool.Exec(ctx, `UPDATE grades SET agent_config = NULLIF($2, '') WHERE run_id = $1`, runID, digest); err != nil {
			t.Fatal(err)
		}
	}
	read := func() []GraderConfiguration {
		t.Helper()
		stored, err := p.r.agentGrader(ctx, p.tenant, p.agent.ID, g.Name)
		if err != nil {
			t.Fatal(err)
		}
		d, err := detailOf(*stored)
		if err != nil {
			t.Fatal(err)
		}
		return d.Configurations
	}
	if raw, err := json.Marshal(read()); err != nil || string(raw) != "[]" {
		t.Errorf("no grades = %s, %v, want an empty list", raw, err)
	}

	// The older configuration has 16 runs, 12 of them passed. The newer one has 3 and one came back to the old one.
	for i := range 15 {
		verdict := "pass"
		if i%5 == 4 {
			verdict = "fail"
		}
		grade(v, "cfg-old", i, "graded", verdict)
	}
	grade(v, "cfg-new", 20, "graded", "pass")
	grade(v, "cfg-new", 21, "graded", "uncertain")
	grade(v, "cfg-new", 40, "graded", "pass")
	grade(v, "cfg-old", 30, "graded", "uncertain")
	grade(v, "cfg-new", 50, "too_large", "")
	grade(v, "", 51, "graded", "pass")
	grade("test-other-"+uuid.NewString(), "cfg-other", 52, "graded", "pass")

	got := read()
	if len(got) != 2 {
		t.Fatalf("configurations = %+v, want 2", got)
	}
	newer, older := got[0], got[1]
	if newer.Digest != "cfg-new" || newer.Graded != 3 || newer.Passed != 2 || newer.EnoughRuns || newer.Rate < 0.66 || newer.Rate > 0.67 ||
		!newer.FirstRunAt.Equal(at(20)) || !newer.LastRunAt.Equal(at(40)) {
		t.Errorf("newer = %+v", newer)
	}
	if older.Digest != "cfg-old" || older.Graded != 16 || older.Passed != 12 || !older.EnoughRuns || older.Rate != 0.75 ||
		!older.FirstRunAt.Equal(at(0)) || !older.LastRunAt.Equal(at(30)) {
		t.Errorf("older = %+v", older)
	}

	for i := range configurationsShown {
		grade(v, fmt.Sprintf("cfg-%d", i), 60+i, "graded", "pass")
	}
	if got = read(); len(got) != configurationsShown || got[0].Digest != "cfg-4" || got[4].Digest != "cfg-0" {
		t.Errorf("configurations = %+v, want the latest %d", got, configurationsShown)
	}
}
