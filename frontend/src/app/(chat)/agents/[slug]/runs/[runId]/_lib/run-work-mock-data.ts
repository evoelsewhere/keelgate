/**
 * Mock runs that did a lot of work, for the run page's stories: a Builder that went through its plan and
 * handed on, and a run of any length. Names, commands and figures are invented.
 */
import type {
  AgentType,
  RunSkills,
  RunSource,
  RunState,
  RunWithAttribution,
} from '@keelgate/shared/api';
import type { MockStreamEvent } from '@keelgate/storybook/mock-event-source';
import type { MockRun } from './run-page-mock-data';

const REPO = 'https://github.com/example-org/ledger';
const START = '2026-10-20T04:57:00Z';
const ID = '9b1d7c40-2e5a-4c1f-8a77-0f5e2b6d3c11';

const at = (seconds: number) => new Date(Date.parse(START) + seconds * 1000).toISOString();
const event = (seconds: number, type: string, payload: unknown): MockStreamEvent => ({
  type,
  data: { at: at(seconds), payload },
});

const SOURCES: RunSource[] = [
  {
    kind: 'pull_request',
    url: `${REPO}/pull/41`,
    label: 'PR #41',
    provider: 'github',
    origin: 'observed',
  },
  { kind: 'trigger', url: `${REPO}/issues/38`, label: 'Issue #38', provider: 'github' },
  {
    kind: 'branch',
    url: `${REPO}/tree/factory/38-override-reload`,
    label: 'branch factory/38-override-reload',
    provider: 'github',
    origin: 'observed',
  },
];

const BUILDER: Partial<AgentType> = {
  id: 'at-builder',
  name: 'Builder',
  slug: 'builder',
  framework: 'evo',
  model_id: 'xiaomi/mimo-v2.6-pro',
  identity_mode: 'autonomous',
  can_run: true,
  can_edit: true,
  budget: { per_run_limit_usd: 15 },
  connectors: [
    {
      connection: 'github',
      actions: ['metadata:read', 'contents:read', 'contents:write', 'pulls:write', 'issues:write'],
    },
  ],
};

const COMMIT = '3f2a9c1e0b7d4f5a6c8e9d0f1a2b3c4d5e6f7a8b';
const skill = (name: string, invocations: number) => ({
  marketplace: 'example-org/skills',
  path: `skills/${name}`,
  name,
  commit: COMMIT,
  bundles: ['delivery'],
  invocations,
});
const DELIVERY = [skill('write-a-test-first', 2), skill('open-a-pull-request', 1), skill('pdf', 0)];
const SKILLS: RunSkills = {
  bundles: [{ slug: 'delivery', name: 'Delivery', skills: DELIVERY }],
  skills: DELIVERY,
};

/** Calls one after another from a clock that they move on. */
function script() {
  const events: MockStreamEvent[] = [];
  let clock = 0;
  let n = 0;
  const say = (text: string) => events.push(event(++clock, 'text_block', { content: text }));
  const call = (
    name: string,
    input: Record<string, unknown>,
    seconds: number,
    content = 'ok',
    failed = false,
    parent?: string,
  ) => {
    const id = `c${++n}`;
    const by = parent ? { parent_tool_use_id: parent } : {};
    events.push(event(++clock, 'tool_use', { id, name, input, ...by }));
    if (name === 'Task' || name === 'run_code') return id;
    clock += seconds;
    events.push(event(clock, 'tool_result', { tool_use_id: id, content, is_error: failed, ...by }));
    return id;
  };
  return {
    events,
    say,
    call,
    push: (type: string, payload: unknown) => events.push(event(++clock, type, payload)),
    result: (id: string, content: string) =>
      events.push(event(++clock, 'tool_result', { tool_use_id: id, content })),
    sh: (command: string, seconds: number, content?: string, failed?: boolean) =>
      call('bash', { command }, seconds, content, failed),
    now: () => clock,
  };
}

const STEPS = [
  'Read the rules and the ticket',
  'Reproduce the bug',
  'Fix the cause',
  'Run every check',
  'Open the pull request',
];

const PROMPT = `Someone asked for work on an issue.

Repository: example-org/ledger
Issue: #38
Title: A saved price override does not count at once`;

const ANSWER = `Done. \`@builder start this issue\` on #38 was a request for my own station's work, so I took the ticket and built the fix.

**What was wrong.** \`handleSetPricingOverride\` wrote the \`model_pricing\` row and answered 204. Prices are billed from a cache that reloaded once an hour, so a saved price was free of budgets for up to an hour.

**What I built.** Both handlers reload the cache after the write. The other gateways hear of it within 15 seconds.

**Evidence.** Four tests reproduce the report and fail on \`main\`. CI is green on #41.

1. A price saved in the console counts for the next request.
2. A price saved on another gateway counts within 15 seconds.`;

const FAIL = `--- FAIL: TestOverrideCountsAtOnce (0.21s)
    GET /v1/models still has no pricing a moment after its price was saved
FAIL	./internal/inferencegw	0.844s

Command exited with code 1`;

const GO = '/workspaces/r1/work/backend/internal/inferencegw';

/** Its work from the first read to the pull request, with a plan that says what it is at. */
function builderEvents(): MockStreamEvent[] {
  const s = script();
  const plan = (active: number) =>
    s.call(
      'update_todos',
      {
        todos: STEPS.map((content, i) => ({
          content,
          status: i < active ? 'completed' : i === active ? 'in_progress' : 'pending',
        })),
      },
      0,
    );
  const read = (path: string) => s.call('read', { path }, 0, 'package inferencegw');
  const edit = (path: string, from: string, to: string) =>
    s.call('edit', { path, edits: [{ oldText: from, newText: to }] }, 0, 'ok');

  s.push('run_state', { state: 'active' });
  s.push('human_message', {
    content: PROMPT,
    event: {
      actor: { name: 'sam-lee', kind: 'person', url: 'https://github.com/sam-lee' },
      verb: 'commented on',
      object: { label: 'issue #38', url: `${REPO}/issues/38` },
      quote: '@builder start this issue',
      preview: {
        title: 'A saved price override does not count at once',
        facts: ['example-org/ledger #38'],
        status: { label: 'Open', tone: 'ok' },
      },
    },
  });
  s.push('sandbox_environment', {
    action: 'create',
    environment: 'factory-dev',
    image: `keelgate-sandbox-go:${COMMIT}`,
  });
  s.say('I read the ticket and the rules of the repository first.');
  plan(0);
  s.sh('gh issue view 38 --repo example-org/ledger --comments', 2, 'A saved price override …');
  for (const f of ['AGENTS.md', 'CONTRIBUTING.md', 'backend/README.md'])
    read(`/workspaces/r1/work/${f}`);
  s.call('Grep', { pattern: 'handleSetPricingOverride' }, 1, `${GO}/handlers_catalog.go:212`);
  read(`${GO}/handlers_catalog.go`);
  read(`${GO}/pricing_db_cache.go`);
  plan(1);
  s.sh('cd $WORKSPACE/work; go build ./...', 120, 'Command timed out after 120s', true);
  s.sh('go test ./internal/inferencegw -run Override', 48, 'ok  	./internal/inferencegw	47.1s');
  s.call(
    'write',
    {
      path: `${GO}/pricing_override_freshness_test.go`,
      content: Array.from({ length: 96 }, (_, i) =>
        i === 0 ? 'package inferencegw' : `// line ${i + 1} of the test`,
      ).join('\n'),
    },
    0,
  );
  s.sh('git worktree add $WORKSPACE/main -b factory/38-override-reload', 1);
  s.sh('go test ./internal/inferencegw -run Freshness', 31, FAIL, true);
  s.say('The test shows the report on `main`. Next I reload the cache after each write.');
  plan(2);
  edit(
    `${GO}/handlers_catalog.go`,
    '	api.JSON(w, http.StatusNoContent, nil)\n}',
    '	if err := h.cache.Reload(ctx); err != nil {\n		h.logger.Warn(ctx, "reload prices", logging.Err(err))\n	}\n	api.JSON(w, http.StatusNoContent, nil)\n}',
  );
  s.push('trigger_message', {
    content: 'A comment on the issue.\n\nComment: Please keep the hourly reload too.',
    trigger_name: 'answer-comment',
    event: {
      actor: { name: 'pat-reviewer', kind: 'person', url: 'https://github.com/pat-reviewer' },
      verb: 'commented on',
      object: { label: 'issue #38', url: `${REPO}/issues/38` },
      quote: 'Please keep the hourly reload too.',
    },
  });
  edit(
    `${GO}/pricing_db_cache.go`,
    'const reloadEvery = time.Hour\n',
    '// Another gateway may have saved a price.\nconst reloadEvery = 15 * time.Second\n',
  );
  edit(
    `${GO}/pricing_db_cache.go`,
    'func (c *Cache) load() error {',
    '// Reload reads the prices again at once.\nfunc (c *Cache) Reload(ctx context.Context) error {',
  );
  s.sh('go test ./internal/inferencegw', 72, 'ok');
  plan(3);
  const task = s.call('Task', { description: 'Look for other callers of the cache' }, 0);
  s.call('Grep', { pattern: 'pricingCache' }, 1, '3 files', false, task);
  s.call('bash', { command: 'go vet ./internal/billing' }, 9, FAIL, true, task);
  s.result(task, 'Two other callers, both read only.');
  for (const [i, target] of ['lint', 'docs-check', 'test', 'deadcode'].entries()) {
    const failed = i === 0;
    s.sh(`make ${target}`, 40 + i * 37, failed ? FAIL : 'ok', failed);
  }
  s.sh('make lint', 38);
  s.call(
    'bash',
    { command: 'curl https://pkg.example.dev/tool' },
    1,
    'egress denied by policy',
    true,
  );
  plan(4);
  s.sh('git add -A && git commit -m "fix: reload prices after a write" && git push', 4);
  s.sh('gh pr create --fill --base main', 5, `${REPO}/pull/41`);
  s.sh('gh pr checks 41 --watch', 540, 'All checks were successful');
  s.call('update_todos', { todos: STEPS.map((content) => ({ content, status: 'completed' })) }, 0);
  s.push('message_complete', { text: ANSWER });
  return s.events;
}

function builderData(state: RunState, minutes: number): RunWithAttribution {
  const over = state !== 'active';
  return {
    id: ID,
    tenant_id: 'example',
    agent_type_id: 'at-builder',
    agent_slug: 'builder',
    agent_name: 'Builder',
    state,
    instance_id: '',
    created_by: 'trigger:start-issue',
    created_by_name: null,
    started_at: START,
    created_at: START,
    updated_at: at(minutes * 60),
    completed_at: over ? at(minutes * 60) : null,
    summary: 'Fix: a saved price override does not count at once',
    model_id: 'xiaomi/mimo-v2.6-pro',
    started_by: { trigger_id: 't-start', trigger_name: 'start-issue', trigger_kind: 'webhook' },
    sources: SOURCES,
    link_chain_id: 'chain-41',
    skills: SKILLS,
    usage: {
      cost_usd: 0.29,
      input_tokens: 84_000,
      output_tokens: 51_300,
      cache_read_tokens: 4_310_000,
      cache_creation_tokens: 0,
      request_count: 247,
    },
  };
}

/** The runs after the Builder's: who, when it started and for how long it ran, in minutes. */
const AFTER: [name: string, from: number, minutes: number, cost: number, state: RunState][] = [
  ['Risk Reviewer', 69, 24, 0.18, 'completed'],
  ['Build Verifier', 69, 45, 0.13, 'completed'],
  ['Builder', 115, 49, 0.21, 'completed'],
  ['Risk Reviewer', 168, 46, 0.14, 'completed'],
  ['Build Verifier', 168, 71, 0.16, 'budget_exhausted'],
  ['QA', 241, 38, 0.24, 'failed'],
];

/** A Builder's run that went through its plan, opened a pull request and handed on to two others. */
export function builderRun(over: Partial<RunWithAttribution> = {}): MockRun {
  const data = { ...builderData('completed', 69), ...over };
  const after = AFTER.map(([name, from, minutes, cost, state], i): RunWithAttribution => ({
    ...builderData(state, from + minutes),
    id: `after-${i}`,
    agent_name: name,
    agent_slug: name.toLowerCase().replace(' ', '-'),
    started_at: at(from * 60),
    created_at: at(from * 60),
    usage: { cost_usd: cost, input_tokens: 0, output_tokens: 0, request_count: 0 },
  }));
  const handed_to = after.slice(0, 2).map((r) => ({
    run_id: r.id,
    agent_slug: r.agent_slug ?? '',
    agent_name: r.agent_name ?? '',
    state: r.state,
    created_at: r.created_at,
  }));
  const runs = [{ ...data, handed_to }, ...after];
  return {
    body: {
      data,
      agent_type: BUILDER,
      can_steer: true,
      trace_url: 'https://grafana.example.com/explore?trace=6d1c0f3b8a2e4f5091a7b3c2d4e5f601',
    },
    usage: { spend_usd: 0.29 },
    events: [...builderEvents(), event(69 * 60, 'run_state', { state: data.state })],
    chain: {
      runs,
      linked_by: 'PR #41',
      total: {
        cost_usd: runs.reduce((sum, r) => sum + (r.usage?.cost_usd ?? 0), 0),
        runs: runs.length,
        others_hidden: false,
      },
    },
  };
}

const PROGRAM = `const files = (await $\`git ls-files 'internal/*.go'\`).output.trim().split('\\n');
let changed = 0;
for (const path of files) {
  const source = await read(path);
  if (!source.includes('ioutil.')) continue;
  await write(path, source.replaceAll('ioutil.ReadAll', 'io.ReadAll'));
  changed++;
}
await $\`go test ./internal/...\`;
\`\${changed} of \${files.length} files changed\``;

/** An Evo run that did most of its work in one program, whose calls are below it. */
export function programRun(): MockRun {
  const s = script();
  s.push('run_state', { state: 'active' });
  s.push('human_message', {
    content: 'Replace ioutil in every package.',
    sender: { type: 'USER', id: 'usr_9d51a3', name: 'Maya Chen' },
  });
  s.say('The change is the same in every file, so I write one program for it.');
  const code = { description: 'Replace ioutil.ReadAll in every package', code: PROGRAM };
  const program = s.call('run_code', code, 0);
  const inside = (name: string, input: Record<string, unknown>, seconds = 0, content?: string) =>
    s.call(name, input, seconds, content, content === FAIL, program);
  inside('bash', { command: "git ls-files 'internal/*.go'" }, 0, 'internal/api/body.go');
  for (const file of ['api/body.go', 'store/blob.go', 'queue/worker.go']) {
    inside('read', { path: `/workspaces/r1/internal/${file}` }, 0, 'package x');
    inside('write', { path: `/workspaces/r1/internal/${file}`, content: 'package x\n' });
  }
  inside('bash', { command: 'go test ./internal/...' }, 41, FAIL);
  s.result(program, 'Script completed\nWall time 42.1 seconds\nOutput:\n3 of 48 files changed');
  s.push('message_complete', { text: 'Three files changed. One test still fails.' });
  s.push('run_state', { state: 'completed' });
  const base = longRun(0);
  const data = { ...base.body.data, summary: 'Replace ioutil in every package' };
  return { ...base, body: { ...base.body, data }, events: s.events };
}

/** A run of `calls` calls with no plan: what the agent says now and then opens its groups. */
export function longRun(calls: number, state: 'active' | 'completed' = 'completed'): MockRun {
  const s = script();
  s.push('run_state', { state: 'active' });
  s.push('human_message', {
    content: 'Go through every package and fix what the linter says.',
    sender: { type: 'USER', id: 'usr_9d51a3', name: 'Maya Chen' },
  });
  for (let i = 0; i < calls; i++) {
    const pkg = `internal/package${Math.floor(i / 12) + 1}`;
    if (i % 12 === 0) s.say(`Now \`${pkg}\`. I read it, fix it and run its tests.`);
    if (i % 3 === 0) s.call('read', { path: `/workspaces/r1/${pkg}/file${i}.go` }, 1, 'package x');
    else if (i % 3 === 1)
      s.call(
        'edit',
        {
          path: `/workspaces/r1/${pkg}/file${i - 1}.go`,
          edits: [{ oldText: 'x := 1\n', newText: 'const x = 1\n' }],
        },
        1,
      );
    else s.sh(`go test ./${pkg} -run Test${i}`, 5, i % 17 === 0 ? FAIL : 'ok', i % 17 === 0);
  }
  if (state === 'completed') {
    s.push('message_complete', { text: 'Every package is clean, and its tests pass.' });
    s.push('run_state', { state });
  }
  const base = builderRun();
  return {
    body: {
      ...base.body,
      data: {
        ...builderData(state, Math.ceil(s.now() / 60)),
        summary: 'Fix what the linter says in every package',
        started_by: undefined,
        created_by: 'usr_9d51a3',
        created_by_name: 'Maya Chen',
        sources: [],
        link_chain_id: undefined,
      },
    },
    usage: base.usage,
    events: s.events,
  };
}
