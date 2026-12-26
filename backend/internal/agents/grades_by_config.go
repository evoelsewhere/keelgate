package agents

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/grading"
)

// A Grader's results for each configuration of its agent.

// configurationsShown is how many of the latest configurations a Grader's detail lists.
const configurationsShown = 5

// GraderConfiguration is how the runs of one configuration of the agent were graded by the
// Grader's current version. The configurations are not a controlled comparison: each graded the
// work that came in while it was in use.
type GraderConfiguration struct {
	// Digest is the runs' agent_config.
	Digest string `json:"digest"`
	// FirstRunAt and LastRunAt are when its first and its last graded run started.
	FirstRunAt time.Time `json:"first_run_at"`
	LastRunAt  time.Time `json:"last_run_at"`
	// Graded counts every graded run, uncertain ones included.
	Graded int `json:"graded"`
	Passed int `json:"passed"`
	// Rate is passed of graded, from 0 to 1.
	Rate float64 `json:"rate"`
	// EnoughRuns is false while graded is under the count a Grader's own status needs.
	EnoughRuns bool `json:"enough_runs"`
}

// graderConfigurations returns the version's results for the configurations that ran last, the
// latest first. Runs without a recorded configuration are left out.
func (r *PostgresRepository) graderConfigurations(ctx context.Context, graderID, version string) ([]GraderConfiguration, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT agent_config, min(run_started_at), max(run_started_at), count(*), count(*) FILTER (WHERE verdict = 'pass')
		FROM grades
		WHERE grader_id = $1 AND version = $2 AND status = 'graded' AND agent_config IS NOT NULL
		GROUP BY agent_config
		ORDER BY max(run_started_at) DESC, agent_config LIMIT $3`, graderID, version, configurationsShown)
	if err != nil {
		return nil, fmt.Errorf("query grader configurations: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (GraderConfiguration, error) {
		var c GraderConfiguration
		scanErr := row.Scan(&c.Digest, &c.FirstRunAt, &c.LastRunAt, &c.Graded, &c.Passed)
		if c.Graded > 0 {
			c.Rate = float64(c.Passed) / float64(c.Graded)
		}
		c.EnoughRuns = grading.EnoughRuns(c.Graded)
		return c, scanErr
	})
	if err != nil {
		return nil, fmt.Errorf("scan grader configurations: %w", err)
	}
	return out, nil
}
