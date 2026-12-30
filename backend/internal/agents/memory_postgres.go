package agents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// memorySQL reads notes in their current version, with what runs said about that version.
const memorySQL = `
	SELECT m.id, m.tenant_id, COALESCE(m.agent_type_id, ''), COALESCE(m.repository, ''), m.state, m.version, m.trust,
	       COALESCE(m.run_id, ''), COALESCE((SELECT a.slug FROM runs r JOIN agent_types a ON a.id = r.agent_type_id WHERE r.id = m.run_id), ''), COALESCE(m.dream_id, ''), m.replaces, m.replaces_versions, m.advice, v.author, COALESCE(m.decided_by, ''), m.decided_at, m.expires_at,
	       m.expires_at <= now(), m.created_at, m.updated_at, v.text, v.reason, v.sources, COALESCE(f.runs, 0), COALESCE(f.helped, 0),
	       COALESCE(f.wrong, 0), COALESCE(f.wrongs, '{}'), COALESCE(f.outside, false)
	FROM   memories m
	JOIN   memory_versions v ON v.memory_id = m.id AND v.version = m.version
	LEFT   JOIN LATERAL (
	       SELECT COUNT(DISTINCT rm.run_id) AS runs,
	              COUNT(*) FILTER (WHERE rm.version = m.version AND rm.feedback = 'helped') AS helped,
	              COUNT(*) FILTER (WHERE rm.version = m.version AND rm.feedback = 'wrong')  AS wrong,
	              (array_agg(rm.feedback_reason ORDER BY rm.given_at DESC)
	                  FILTER (WHERE rm.version = m.version AND rm.feedback = 'wrong'))[1:3] AS wrongs,
	              BOOL_OR(rm.feedback_outside) FILTER (WHERE rm.version = m.version AND rm.feedback = 'wrong') AS outside
	       FROM   run_memories rm WHERE rm.memory_id = m.id) f ON true`

func scanMemory(row pgx.CollectableRow) (Memory, error) {
	var m Memory
	err := row.Scan(&m.ID, &m.TenantID, &m.AgentTypeID, &m.Repository, &m.State, &m.Version, &m.Trust, &m.RunID, &m.RunAgent, &m.DreamID, &m.Replaces, &m.replacesVersions, &m.Advice, &m.Author,
		&m.DecidedBy, &m.DecidedAt, &m.ExpiresAt, &m.Expired, &m.CreatedAt, &m.UpdatedAt, &m.Text, &m.Reason, &m.Sources,
		&m.Runs, &m.Helped, &m.Wrong, &m.Wrongs, &m.wrongOutside)
	if m.State == MemoryProposed {
		m.WaitsUntil, m.Undecided = new(m.CreatedAt.Add(proposalWaits)), m.undecidedAt(time.Now())
	}
	return m, err
}

func (r *PostgresRepository) readMemories(ctx context.Context, query string, args ...any) ([]Memory, error) {
	rows, err := r.pool.Query(ctx, memorySQL+query, args...)
	if err != nil {
		return nil, fmt.Errorf("query memories: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanMemory)
	if err != nil {
		return nil, fmt.Errorf("read memories: %w", err)
	}
	return out, nil
}

// OwnerMemories are the notes of an owner: its proposals that still wait, then the ones in use, then the latest others,
// last those that made room for newer ones, so that these do not push out what a person decided. A
// proposal that nobody decided on in time is left out, so it takes no room and its words can be proposed again.
func (r *PostgresRepository) OwnerMemories(ctx context.Context, tenantID string, o MemoryOwner) ([]Memory, error) {
	return r.ownerMemories(ctx, tenantID, o, time.Now().Add(-proposalWaits))
}

// ListedMemories are OwnerMemories, then the latest proposals that nobody decided on in time, for a person to read.
func (r *PostgresRepository) ListedMemories(ctx context.Context, tenantID string, o MemoryOwner) ([]Memory, error) {
	// One moment parts the two reads, so that no proposal is in both or in none.
	since := time.Now().Add(-proposalWaits)
	notes, err := r.ownerMemories(ctx, tenantID, o, since)
	if err != nil {
		return nil, err
	}
	undecided, err := r.readMemories(ctx, `
		WHERE  m.tenant_id = $1 AND ($2 <> '' AND m.agent_type_id = $2 OR $3 <> '' AND m.repository = $3)
		AND    m.state = 'proposed' AND m.created_at <= $4
		ORDER  BY m.created_at DESC, m.id LIMIT $5`, tenantID, o.AgentTypeID, o.Repository, since, listedUndecided)
	return append(notes, undecided...), err
}

func (r *PostgresRepository) ownerMemories(ctx context.Context, tenantID string, o MemoryOwner, since time.Time) ([]Memory, error) {
	return r.readMemories(ctx, `
		WHERE  m.tenant_id = $1 AND ($2 <> '' AND m.agent_type_id = $2 OR $3 <> '' AND m.repository = $3)
		AND    (m.state <> 'proposed' OR m.created_at > $4)
		ORDER  BY CASE m.state WHEN 'proposed' THEN 0 WHEN 'active' THEN 1 ELSE 2 END, m.decided_by IS NOT DISTINCT FROM '`+retiredForRoom+`',
		          m.updated_at DESC, m.id
		LIMIT  200`, tenantID, o.AgentTypeID, o.Repository, since)
}

func (r *PostgresRepository) Memory(ctx context.Context, tenantID, id string) (*Memory, error) {
	found, err := r.readMemories(ctx, ` WHERE m.tenant_id = $1 AND m.id = $2`, tenantID, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, ErrNotFound
	}
	return &found[0], nil
}

// UsableMemories are the notes in use, not expired, of an agent and of repositories.
func (r *PostgresRepository) UsableMemories(ctx context.Context, tenantID, agentTypeID string, repositories []string) ([]Memory, error) {
	if repositories == nil {
		repositories = []string{}
	}
	return r.readMemories(ctx, `
		WHERE  m.tenant_id = $1 AND m.state = 'active' AND m.expires_at > now()
		AND    (m.agent_type_id = $2 OR m.repository = ANY($3))
		ORDER  BY m.updated_at DESC, m.id LIMIT 200`, tenantID, agentTypeID, repositories)
}

// MemoryRepositories are the repositories with notes in use or waiting, by name.
func (r *PostgresRepository) MemoryRepositories(ctx context.Context, tenantID string) ([]MemoryRepository, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT repository, COUNT(*) FILTER (WHERE state = 'active' AND expires_at > now()), COUNT(*) FILTER (WHERE state = 'proposed' AND created_at > $2)
		FROM   memories WHERE tenant_id = $1 AND repository IS NOT NULL
		GROUP  BY repository ORDER BY repository`, tenantID, time.Now().Add(-proposalWaits))
	if err != nil {
		return nil, fmt.Errorf("query memory repositories: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MemoryRepository, error) {
		var m MemoryRepository
		err := row.Scan(&m.Repository, &m.Active, &m.Waiting)
		return m, err
	})
}

// WaitingProposals are the owners of a tenant with proposals that still wait, the one that waits longest first, and the
// agents among them. An owner whose agent is deleted or belongs to a comparison has no agent here. What the caller may see
// of them is for the service to say, so there is no limit here that others' proposals could use up.
func (r *PostgresRepository) WaitingProposals(ctx context.Context, tenantID string) ([]WaitingOwner, []AgentType, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT COALESCE(agent_type_id, ''), COALESCE(repository, ''), COUNT(*), MIN(created_at) AS oldest
		FROM   memories WHERE tenant_id = $1 AND state = 'proposed' AND created_at > $2
		GROUP  BY agent_type_id, repository ORDER BY oldest, agent_type_id, repository`, tenantID, time.Now().Add(-proposalWaits))
	if err != nil {
		return nil, nil, fmt.Errorf("query waiting memories: %w", err)
	}
	var agents []string
	owners, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (WaitingOwner, error) {
		var o WaitingOwner
		scanErr := row.Scan(&o.AgentTypeID, &o.Repository, &o.Waiting, &o.OldestAt)
		if o.AgentTypeID != "" {
			agents = append(agents, o.AgentTypeID)
		}
		return o, scanErr
	})
	if err != nil {
		return nil, nil, fmt.Errorf("read waiting memories: %w", err)
	}
	if len(agents) == 0 {
		return owners, nil, nil
	}
	types, err := r.listAgentTypes(ctx, `
		SELECT `+agentTypeColumns+`
		FROM agent_types WHERE tenant_id = $1 AND id = ANY($2) AND deleted_at IS NULL AND trial_of IS NULL`, tenantID, agents)
	return owners, types, err
}

// lockMemoryOwner makes the writers of one owner's notes take turns, so its limits hold.
func (r *PostgresRepository) lockMemoryOwner(ctx context.Context, tenantID string, o MemoryOwner) error {
	if _, err := r.pool.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "memories/"+tenantID+"/"+o.AgentTypeID+"/"+o.Repository); err != nil {
		return fmt.Errorf("lock the memories of an owner: %w", err)
	}
	return nil
}

// declines reports whether a person, or later runs, decided lately against the words that a run or the tidying writes. What
// a person writes or accepts is not held to it, and a note that made room for another one was not wrong.
func (m Memory) declines(written Memory, now time.Time) bool {
	return (written.State == MemoryProposed || written.unvouched()) && m.DecidedBy != retiredForRoom && (m.State == MemoryRejected || m.State == MemoryRetired) &&
		m.decidedSince(now.Add(-declinedFor)) && sameMemory(m.Text, written.Text)
}

func (m Memory) decidedSince(t time.Time) bool { return m.DecidedAt != nil && m.DecidedAt.After(t) }

// roomFor refuses one more note in the state for the owner, and names the note that says the same already. When a run
// writes a note where the places in use are taken, the weakest one makes room.
func (r *PostgresRepository) roomFor(ctx context.Context, m Memory) (same *Memory, err error) {
	notes, err := r.OwnerMemories(ctx, m.TenantID, m.owner())
	if err != nil {
		return nil, err
	}
	n, declined, now := 0, false, time.Now()
	for i, x := range notes {
		declined = declined || x.declines(m, now)
		if x.ID == m.ID || x.State == MemoryActive && x.Expired {
			continue
		}
		if (x.State == MemoryActive || x.State == MemoryProposed && m.State == MemoryProposed) && sameMemory(x.Text, m.Text) {
			return &notes[i], nil
		}
		if x.State == m.State {
			n++
		}
	}
	if declined {
		return nil, ErrMemoryDeclined
	}
	return nil, r.makeRoom(ctx, m, notes, n)
}

// makeRoom refuses m beside n others in its state when that is too many, unless a weaker note can go for it.
func (r *PostgresRepository) makeRoom(ctx context.Context, m Memory, notes []Memory, n int) error {
	limit := maxActiveMemories
	if m.State == MemoryProposed {
		limit = maxWaitingMemories
	}
	if n < limit {
		return nil
	}
	if weak := weakest(notes); weak != nil && m.unvouched() {
		return r.retireMemory(ctx, *weak, retiredForRoom)
	}
	return fmt.Errorf("%w: %d is the most for one agent or repository", ErrMemoryLimit, limit)
}

// retireMemory takes a note out of use. by is who did, or retiredForRoom or retiredWrong.
func (r *PostgresRepository) retireMemory(ctx context.Context, m Memory, by string) error {
	if _, err := r.pool.Exec(ctx, `
		UPDATE memories SET state = 'retired', decided_by = $3, decided_at = now(), updated_at = now(), advice = ''
		WHERE  tenant_id = $1 AND id = $2`, m.TenantID, m.ID, by); err != nil {
		return fmt.Errorf("retire a memory: %w", err)
	}
	retired, err := r.Memory(ctx, m.TenantID, m.ID)
	if err != nil {
		return err
	}
	return events.Publish(ctx, r.pool, memoryEvent(events.MemoryUpdated, *retired, memoryChanges(m, *retired)...))
}

// CreateMemory stores a new note. When one that says the same is there already, that one is returned and created is false.
func (r *PostgresRepository) CreateMemory(ctx context.Context, m Memory) (*Memory, bool, error) {
	var saved *Memory
	created := false
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if lockErr := r.lockMemoryOwner(ctx, m.TenantID, m.owner()); lockErr != nil {
			return lockErr
		}
		if m.State == MemoryActive {
			m.DecidedBy, m.DecidedAt = m.Author, new(time.Now().UTC())
		}
		same, err := r.roomFor(ctx, m)
		if err != nil {
			return err
		}
		if same != nil {
			saved = same
			return nil
		}
		_, err = r.pool.Exec(ctx, `
			INSERT INTO memories (id, tenant_id, agent_type_id, repository, state, trust, run_id, dream_id, decided_by, decided_at, expires_at, replaces, replaces_versions)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			m.ID, m.TenantID, storage.NullIfZero(m.AgentTypeID), storage.NullIfZero(m.Repository), m.State, m.Trust,
			storage.NullIfZero(m.RunID), storage.NullIfZero(m.DreamID), storage.NullIfZero(m.DecidedBy), m.DecidedAt, m.ExpiresAt, append([]string{}, m.Replaces...), versionsOrNone(m.replacesVersions))
		if isUniqueViolation(err) {
			return errRunProposed
		}
		if err != nil {
			return fmt.Errorf("insert memory: %w", err)
		}
		if err = r.putMemoryVersion(ctx, m.ID, 1, m.MemoryBody, m.Author); err != nil {
			return err
		}
		created = true
		if saved, err = r.Memory(ctx, m.TenantID, m.ID); err != nil {
			return err
		}
		return events.Publish(ctx, r.pool, memoryEvent(events.MemoryCreated, *saved))
	})
	return saved, created, err
}

func (r *PostgresRepository) putMemoryVersion(ctx context.Context, id string, version int, b MemoryBody, author string) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO memory_versions (memory_id, version, text, reason, sources, author) VALUES ($1, $2, $3, $4, $5, $6)`,
		id, version, b.Text, b.Reason, b.Sources, author)
	if err != nil {
		return fmt.Errorf("insert memory version: %w", err)
	}
	return nil
}

// ChangeMemory lets change edit the note as it is stored now, and stores it with a new version when its content changed.
// by is who changes it. ErrMemoryChanged is returned when the stored version is not version.
func (r *PostgresRepository) ChangeMemory(ctx context.Context, tenantID, id string, version int, by string, change func(*Memory) error) (*Memory, error) {
	var saved *Memory
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := r.Memory(ctx, tenantID, id)
		if err != nil {
			return err
		}
		if err = r.lockMemoryOwner(ctx, tenantID, before.owner()); err != nil {
			return err
		}
		// Read again: the owner's notes stand still from here.
		if before, err = r.Memory(ctx, tenantID, id); err != nil {
			return err
		}
		if before.Version != version {
			return ErrMemoryChanged
		}
		m := *before
		if err = change(&m); err != nil {
			return err
		}
		if err = r.putMemory(ctx, *before, &m, by); err != nil {
			return err
		}
		if saved, err = r.Memory(ctx, tenantID, id); err != nil {
			return err
		}
		return events.Publish(ctx, r.pool, memoryEvent(events.MemoryUpdated, *saved, memoryChanges(*before, *saved)...))
	})
	return saved, err
}

// putMemory stores m, which was before, with a new version when its content changed.
func (r *PostgresRepository) putMemory(ctx context.Context, before Memory, m *Memory, by string) error {
	// First, so that the notes it stands for do not count against it.
	if err := r.retireReplaced(ctx, before, *m, by); err != nil {
		return err
	}
	edited := m.Text != before.Text || m.Reason != before.Reason || !equalStrings(m.Sources, before.Sources)
	if m.State == MemoryActive && (edited || before.State != MemoryActive || before.Expired) {
		if err := r.mayUse(ctx, *m, by); err != nil {
			return err
		}
	}
	if edited {
		m.Version++
		if err := r.putMemoryVersion(ctx, m.ID, m.Version, m.MemoryBody, by); err != nil {
			return err
		}
	}
	var decidedBy *string
	var decidedAt *time.Time
	// Whoever changes the note of a run vouches for it, so it makes no room for others any more.
	if m.State != before.State || before.unvouched() {
		decidedBy, decidedAt = &by, new(time.Now().UTC())
	}
	if _, err := r.pool.Exec(ctx, `
		UPDATE memories SET state = $3, version = $4, trust = $5, expires_at = $6, updated_at = now(), advice = '',
		       decided_by = COALESCE($7, decided_by), decided_at = COALESCE($8, decided_at)
		WHERE  tenant_id = $1 AND id = $2`, m.TenantID, m.ID, m.State, m.Version, m.Trust, m.ExpiresAt, decidedBy, decidedAt); err != nil {
		return fmt.Errorf("update memory: %w", err)
	}
	return nil
}

// mayUse refuses a note that comes into use beside too many others, or beside one that says the same.
func (r *PostgresRepository) mayUse(ctx context.Context, m Memory, by string) error {
	m.DecidedBy = by
	same, err := r.roomFor(ctx, m)
	if err == nil && same != nil {
		return ErrMemoryKnown
	}
	return err
}

// retireReplaced retires the notes in use that m stands for, when m comes into use for the first time: a proposal that is
// accepted, or a rejected one that is restored. A retired note was in use before and has replaced them already.
func (r *PostgresRepository) retireReplaced(ctx context.Context, before, m Memory, by string) error {
	first := before.State == MemoryProposed || before.State == MemoryRejected
	if !first || m.State != MemoryActive {
		return nil
	}
	for _, id := range m.Replaces {
		old, err := r.Memory(ctx, m.TenantID, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if old.owner() != m.owner() {
			continue
		}
		// The proposal was written from a note in use in this version. A person corrected it since, or took it out of use, and
		// its text would come back with the proposal.
		if version, known := m.replacesVersions[id]; old.State != MemoryActive || known && version != old.Version {
			return ErrMemoryOutdated
		}
		if err = r.retireMemory(ctx, *old, by); err != nil {
			return err
		}
	}
	return nil
}

func versionsOrNone(v map[string]int) map[string]int {
	if v == nil {
		return map[string]int{}
	}
	return v
}

func equalStrings(a, b []string) bool {
	return len(without(a, b))+len(without(b, a)) == 0
}

// GiveMemories records the notes a run got, each version once. A note that the run started with and finds again keeps its
// record. When somebody changed it meanwhile, the run has read both versions.
func (r *PostgresRepository) GiveMemories(ctx context.Context, runID, given string, notes []Memory) error {
	ids, versions := make([]string, len(notes)), make([]int, len(notes))
	for i, m := range notes {
		ids[i], versions[i] = m.ID, m.Version
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO run_memories (run_id, memory_id, version, given)
		SELECT $1, n.id, n.version, $2 FROM unnest($3::text[], $4::int[]) AS n(id, version)
		ON CONFLICT (run_id, memory_id, version) DO NOTHING`, runID, given, ids, versions)
	if err != nil {
		return fmt.Errorf("record the memories of a run: %w", err)
	}
	return nil
}

// PutFeedback records what a run says about a note it got, for the version that it read last, and whether somebody outside
// caused the run. ErrNotFound is returned for a note it did not get. A note that a run wrote, and that more runs called
// wrong than helpful, goes out of use: nobody else looks at it. Runs that somebody outside caused have no say in that.
func (r *PostgresRepository) PutFeedback(ctx context.Context, runID, memoryID string, f MemoryFeedback, reason string, outside bool) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if err := r.recordFeedback(ctx, runID, memoryID, f, reason, outside); err != nil || f != FeedbackWrong || outside {
			return err
		}
		return r.retireWrong(ctx, memoryID)
	})
}

func (r *PostgresRepository) retireWrong(ctx context.Context, memoryID string) error {
	var tenantID string
	var owner MemoryOwner
	err := r.pool.QueryRow(ctx, `SELECT tenant_id, COALESCE(agent_type_id, ''), COALESCE(repository, '') FROM memories WHERE id = $1`, memoryID).
		Scan(&tenantID, &owner.AgentTypeID, &owner.Repository)
	if err != nil {
		return fmt.Errorf("read the owner of a memory: %w", err)
	}
	if err = r.lockMemoryOwner(ctx, tenantID, owner); err != nil {
		return err
	}
	m, err := r.Memory(ctx, tenantID, memoryID)
	if err != nil || !m.unvouched() {
		return err
	}
	var wrong bool
	if err = r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE feedback = 'wrong') > COUNT(*) FILTER (WHERE feedback = 'helped')
		FROM   run_memories WHERE memory_id = $1 AND version = $2 AND NOT feedback_outside`, memoryID, m.Version).Scan(&wrong); err != nil {
		return fmt.Errorf("count what runs said about a memory: %w", err)
	}
	if !wrong {
		return nil
	}
	return r.retireMemory(ctx, *m, retiredWrong)
}

func (r *PostgresRepository) recordFeedback(ctx context.Context, runID, memoryID string, f MemoryFeedback, reason string, outside bool) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE run_memories SET feedback = $3, feedback_reason = $4, feedback_at = now(), feedback_outside = $5
		WHERE  run_id = $1 AND memory_id = $2 AND version = (SELECT MAX(version) FROM run_memories WHERE run_id = $1 AND memory_id = $2)`,
		runID, memoryID, f, reason, outside)
	if err != nil {
		return fmt.Errorf("record memory feedback: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// GivenMemories are the notes a run got, as they were then, those it started with first.
func (r *PostgresRepository) GivenMemories(ctx context.Context, runID string) ([]GivenMemory, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT rm.memory_id, COALESCE(m.agent_type_id, ''), COALESCE(m.repository, ''), rm.version, rm.version <> m.version,
		       m.state, m.trust, v.text, v.reason, v.sources, rm.given, rm.given_at, COALESCE(rm.feedback, ''), rm.feedback_reason
		FROM   run_memories rm
		JOIN   memories m ON m.id = rm.memory_id
		JOIN   memory_versions v ON v.memory_id = rm.memory_id AND v.version = rm.version
		WHERE  rm.run_id = $1
		ORDER  BY rm.given DESC, rm.given_at, m.agent_type_id NULLS LAST, rm.memory_id, rm.version`, runID)
	if err != nil {
		return nil, fmt.Errorf("query the memories of a run: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (GivenMemory, error) {
		var g GivenMemory
		err := row.Scan(&g.ID, &g.AgentTypeID, &g.Repository, &g.Version, &g.ChangedSince, &g.State, &g.Trust, &g.Text, &g.Reason, &g.Sources,
			&g.Given, &g.GivenAt, &g.Feedback, &g.FeedbackReason)
		return g, err
	})
}

// ProposalOf is the note a run proposed, or nil.
func (r *PostgresRepository) ProposalOf(ctx context.Context, runID string) (*Memory, error) {
	found, err := r.readMemories(ctx, ` WHERE m.run_id = $1`, runID)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// CauseBefore is what caused the latest run of the chain before run that no agent handed on. found is false without one.
func (r *PostgresRepository) CauseBefore(ctx context.Context, run Run) (cause Run, found bool, err error) {
	rows, err := r.collectRunRows(ctx, selectRunRow+`
		WHERE r.tenant_id = $1 AND r.link_chain_id = $2::uuid AND r.created_at < $3 ORDER BY r.created_at DESC, r.id LIMIT 200`,
		[]any{run.TenantID, run.LinkChainID, run.CreatedAt})
	if err != nil {
		return Run{}, false, err
	}
	for _, before := range rows {
		if !before.StartedBy.handedOver() {
			return before, true, nil
		}
	}
	return Run{}, false, nil
}

// OutsiderJoined reports whether a message that nobody known caused reached run, its cause or a run between them in their
// chain. One of an agent says so too, since the agent passes on what it read, and so does a run whose messages were deleted.
// What a GitHub App caused is work that agents handed on, as in handedOver.
func (r *PostgresRepository) OutsiderJoined(ctx context.Context, cause, run Run) (bool, error) {
	var joined bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
		       SELECT 1 FROM runs r
		       WHERE  r.tenant_id = $1
		       AND    (r.id IN ($2, $3) OR r.link_chain_id = NULLIF($4, '')::uuid AND r.created_at BETWEEN $5 AND $6)
		       AND    (r.record_deleted_at IS NOT NULL OR EXISTS (
		              SELECT 1 FROM run_events e WHERE e.run_id = r.id
		              AND (e.event_type = $7 AND e.payload->'sender'->>'type' = $8
		                   OR e.event_type = $9
		                   AND COALESCE(e.payload->'sender'->>'match', $10) = $10
		                   AND NOT COALESCE((e.payload->'sender'->>'listed')::boolean, false)
		                   AND NOT (COALESCE(e.payload->'sender'->>'provider', '') = $11 AND COALESCE(e.payload->'sender'->>'name', '') LIKE '%[bot]')))))`,
		run.TenantID, cause.ID, run.ID, run.LinkChainID, cause.CreatedAt, run.CreatedAt,
		eventHumanMessage, events.PrincipalAgent, eventTriggerMessage, senderMatchNone, string(RunSourceProviderGitHub)).Scan(&joined)
	if err != nil {
		return false, fmt.Errorf("look for messages from outside: %w", err)
	}
	return joined, nil
}

var errRunProposed = errors.New("this run wrote a memory already, and one is the most for a run")
