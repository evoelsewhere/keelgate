-- +goose Up
-- +goose StatementBegin
-- The hidden agent that tries versions of another one. It holds the right to call their models and no other.
ALTER TABLE agent_types ADD COLUMN trial_of TEXT;
CREATE UNIQUE INDEX agent_types_trial_of_key ON agent_types (trial_of) WHERE trial_of IS NOT NULL AND deleted_at IS NULL;

-- What a command that runs before an agent is for: a schedule's look for work, the preparation of a case, or the start of
-- a trial.
ALTER TABLE run_checks ADD COLUMN purpose TEXT NOT NULL DEFAULT 'work' CHECK (purpose IN ('work', 'seal', 'trial'));

-- The cases of an agent. revision counts the changes of what a trial sees or is held to.
CREATE TABLE eval_cases (
    id                    TEXT        PRIMARY KEY,
    tenant_id             TEXT        NOT NULL,
    agent_type_id         TEXT        NOT NULL,
    name                  TEXT        NOT NULL,
    message               TEXT        NOT NULL,
    prepare_command       TEXT        NOT NULL DEFAULT '',
    check_command         TEXT        NOT NULL,
    questions             JSONB       NOT NULL DEFAULT '[]',
    from_run_id           TEXT,
    revision              INTEGER     NOT NULL DEFAULT 1,
    -- The folder the trials start from. seal_key names the kept copy, and seal_run_id the run that makes it.
    seal_state            TEXT        NOT NULL DEFAULT 'waiting' CHECK (seal_state IN ('waiting', 'running', 'ready', 'failed')),
    seal_key              TEXT,
    seal_run_id           TEXT,
    seal_began_at         TIMESTAMPTZ,
    seal_error            TEXT        NOT NULL DEFAULT '',
    sealed_at             TIMESTAMPTZ,
    created_by            TEXT        NOT NULL,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at           TIMESTAMPTZ
);
CREATE INDEX eval_cases_agent_idx ON eval_cases (tenant_id, agent_type_id) WHERE archived_at IS NULL;

-- A comparison of two versions over the cases of an agent.
CREATE TABLE eval_trials (
    id            TEXT          PRIMARY KEY,
    tenant_id     TEXT          NOT NULL,
    agent_type_id TEXT          NOT NULL,
    before        JSONB         NOT NULL,
    after         JSONB         NOT NULL,
    before_key    TEXT          NOT NULL,
    after_key     TEXT          NOT NULL,
    -- The cases as they were when it began, id and revision.
    cases         JSONB         NOT NULL,
    grader_model  TEXT          NOT NULL DEFAULT '',
    limit_usd     NUMERIC(12,4) NOT NULL,
    state         TEXT          NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'done', 'stopped')),
    verdict       TEXT          NOT NULL DEFAULT '' CHECK (verdict IN ('', 'worse', 'no_difference', 'unsure')),
    case_verdicts JSONB         NOT NULL DEFAULT '{}',
    stop_reason   TEXT          NOT NULL DEFAULT '',
    created_by    TEXT          NOT NULL,
    created_at    TIMESTAMPTZ   NOT NULL DEFAULT now(),
    ended_at      TIMESTAMPTZ
);
CREATE INDEX eval_trials_agent_idx ON eval_trials (tenant_id, agent_type_id, created_at DESC);
-- One comparison of an agent at a time.
CREATE UNIQUE INDEX eval_trials_open_key ON eval_trials (agent_type_id) WHERE state IN ('queued', 'running');

-- One run of one version on one case. A result is used again by later comparisons of the same version and revision.
CREATE TABLE eval_results (
    id          TEXT          PRIMARY KEY,
    tenant_id   TEXT          NOT NULL,
    trial_id    TEXT          NOT NULL REFERENCES eval_trials(id) ON DELETE CASCADE,
    case_id     TEXT          NOT NULL REFERENCES eval_cases(id) ON DELETE CASCADE,
    revision    INTEGER       NOT NULL,
    version_key TEXT          NOT NULL,
    side        TEXT          NOT NULL CHECK (side IN ('before', 'after')),
    round       TEXT          NOT NULL CHECK (round IN ('base', 'screen', 'confirm')),
    run_id      TEXT          NOT NULL UNIQUE,
    state       TEXT          NOT NULL DEFAULT 'running' CHECK (state IN ('running', 'checking', 'done', 'error')),
    passed      BOOLEAN,
    output      TEXT          NOT NULL DEFAULT '',
    answers     JSONB         NOT NULL DEFAULT '[]',
    cost_usd    NUMERIC(12,6) NOT NULL DEFAULT 0,
    started_at  TIMESTAMPTZ   NOT NULL DEFAULT now(),
    ended_at    TIMESTAMPTZ
);
CREATE INDEX eval_results_trial_idx ON eval_results (trial_id, started_at);
CREATE INDEX eval_results_version_idx ON eval_results (case_id, version_key, ended_at DESC) WHERE state = 'done';

-- Whether an agent takes a new version that no comparison tried: off, warn or hold.
CREATE TABLE eval_gates (
    agent_type_id TEXT        PRIMARY KEY,
    tenant_id     TEXT        NOT NULL,
    gate          TEXT        NOT NULL CHECK (gate IN ('off', 'warn', 'hold')),
    updated_by    TEXT        NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE eval_gates;
DROP TABLE eval_results;
DROP TABLE eval_trials;
DROP TABLE eval_cases;
ALTER TABLE run_checks DROP COLUMN purpose;
-- Without the column the hidden agents would be ordinary ones that anybody can start.
UPDATE agent_types SET deleted_at = now() WHERE trial_of IS NOT NULL AND deleted_at IS NULL;
DROP INDEX agent_types_trial_of_key;
ALTER TABLE agent_types DROP COLUMN trial_of;
-- +goose StatementEnd
