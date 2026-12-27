import { describe, expect, it } from 'vitest';

import {
  coalesceErrors,
  coalesceFrom,
  describeMatchCondition,
  deriveFieldKey,
  initialState,
  matchConditionFrom,
  matchContainsFrom,
  admissionSummary,
  summaryText,
  parallelWord,
  previewBody,
  resolvedFields,
  validateFields,
  senderRestrictionFrom,
  splitIds,
  splitFilterValues,
  stepsFor,
  toDraft,
  DEFAULT_ROUTING,
  EMPTY_MESSAGE,
  messageHint,
  validateCoalesce,
  validateDelivery,
  validateFilters,
  validateTarget,
} from './wizard-state';
import { SHARED_STEPS } from './shared-steps';
import { TRIGGER_KINDS } from './kinds';
import { NEW_SOURCE } from './types';
import type { TriggerWizardSource, WizardContext, WizardField, WizardState } from './types';

const SOURCES: TriggerWizardSource[] = [
  { id: 'src-1', name: 'acme/widgets', provider: 'github', category: 'webhook' },
];
const AGENTS = [{ id: 'at-1', slug: 'coder', name: 'Coder' }];

const CONTEXT: WizardContext = {
  agents: AGENTS,
  sources: SOURCES,
  ingestHost: 'local.keelgate.evoelsewhere.asia:8443',
};

function field(overrides: Partial<WizardField> = {}): WizardField {
  return { id: 'f1', label: 'Question', type: 'text', required: true, ...overrides };
}

function state(overrides: Partial<WizardState> = {}): WizardState {
  return {
    ...initialState(TRIGGER_KINDS.webhook, SOURCES),
    name: 'github-push',
    promptTemplate: 'Review {{ event.ref }}',
    agentTypeId: 'at-1',
    ...overrides,
  };
}

describe('stepsFor', () => {
  it('puts the kind step first and the shared three after', () => {
    expect(stepsFor(TRIGGER_KINDS.webhook, SHARED_STEPS).map((s) => s.id)).toEqual([
      'source',
      'target',
      'delivery',
      'review',
    ]);
    expect(stepsFor(TRIGGER_KINDS.scheduled, SHARED_STEPS).map((s) => s.id)).toEqual([
      'schedule',
      'target',
      'delivery',
      'review',
    ]);
    expect(stepsFor(TRIGGER_KINDS.manual, SHARED_STEPS).map((s) => s.id)).toEqual([
      'inputs',
      'target',
      'delivery',
      'review',
    ]);
  });
});

describe('initialState', () => {
  it('applies the kind defaults over the shared ones', () => {
    expect(initialState(TRIGGER_KINDS.webhook, SOURCES).overflow).toBe('wait');
    expect(initialState(TRIGGER_KINDS.webhook, SOURCES).maxParallel).toBe(4);
    // A schedule that overlaps itself is nearly always a mistake.
    expect(initialState(TRIGGER_KINDS.scheduled, SOURCES).overflow).toBe('replace');
    expect(initialState(TRIGGER_KINDS.scheduled, SOURCES).maxParallel).toBe(1);
  });

  it('preselects the first source so the common case is one click', () => {
    expect(initialState(TRIGGER_KINDS.webhook, SOURCES).sourceChoice).toBe('src-1');
    expect(initialState(TRIGGER_KINDS.webhook, []).sourceChoice).toBe('');
  });
});

describe('deriveFieldKey', () => {
  it('snake_cases a label', () => {
    expect(deriveFieldKey('Row limit', 0)).toBe('row_limit');
    expect(deriveFieldKey('Question', 0)).toBe('question');
  });

  it('collapses punctuation and runs of separators', () => {
    expect(deriveFieldKey('Customer  ID / ref', 0)).toBe('customer_id_ref');
    expect(deriveFieldKey('  Trailing --- ', 0)).toBe('trailing');
  });

  it('falls back to a positional key when nothing survives', () => {
    expect(deriveFieldKey('', 0)).toBe('field_1');
    expect(deriveFieldKey('***', 2)).toBe('field_3');
  });
});

describe('resolvedFields', () => {
  it('drops unlabelled rows and keys the rest', () => {
    const fields = [
      field({ id: 'a', label: 'Question' }),
      field({ id: 'b', label: '   ' }),
      field({ id: 'c', label: 'Row limit', type: 'number', required: false }),
    ];
    expect(resolvedFields(fields)).toEqual([
      { name: 'question', label: 'Question', type: 'text', required: true },
      { name: 'row_limit', label: 'Row limit', type: 'number', required: false },
    ]);
  });
});

describe('validateFields', () => {
  it('asks a choice for its choices, and sends them once each', () => {
    const choice = field({ label: 'Env', type: 'choice', choices: ' \n' });
    expect(validateFields([choice])).toEqual({
      valid: false,
      hint: 'Enter the choices of Env.',
    });
    const filled = { ...choice, choices: ' staging\n\nproduction \nstaging' };
    expect(validateFields([filled]).valid).toBe(true);
    expect(resolvedFields([filled])[0]?.choices).toEqual(['staging', 'production']);
    expect(previewBody([filled])).toContain('"env": "staging"');
    // Choices that another type hides are not sent.
    expect(resolvedFields([{ ...filled, type: 'text' }])[0]).not.toHaveProperty('choices');
  });

  it('refuses two fields with one key', () => {
    const fields = [field({ id: 'a', label: 'Row limit' }), field({ id: 'b', label: 'row-limit' })];
    expect(validateFields(fields)).toEqual({
      valid: false,
      hint: 'Two fields have the key row_limit. Change one label.',
    });
  });

  it('sends the key that the step shows when a row above has no label', () => {
    const fields = [field({ id: 'a', label: '' }), field({ id: 'b', label: '環境' })];
    expect(resolvedFields(fields)[0]?.name).toBe(deriveFieldKey('環境', 1));
  });
});

describe('previewBody', () => {
  it('shows string values, since the API takes a string map', () => {
    const body = previewBody([
      field({ id: 'a', label: 'Question' }),
      field({ id: 'b', label: 'Row limit', type: 'number' }),
      field({ id: 'c', label: 'Dry run', type: 'boolean' }),
    ]);
    expect(JSON.parse(body)).toEqual({
      variables: { question: '…', row_limit: '0', dry_run: 'true' },
    });
  });
});

describe('shared step validation', () => {
  it('asks the target step for an agent, and nothing else', () => {
    expect(validateTarget(state({ agentTypeId: '' })).valid).toBe(false);
    expect(validateTarget(state({ agentTypeId: 'at-1' })).valid).toBe(true);
    // The queue bounds moved to Delivery, so an out-of-range one must not
    // block the step that no longer shows it.
    expect(validateTarget(state({ maxParallel: 33 })).valid).toBe(true);
    expect(validateTarget(state({ overflow: 'wait', maxQueueDepth: 0 })).valid).toBe(true);
  });

  it('bounds all three queue limits on the delivery step', () => {
    expect(validateDelivery(state({ maxParallel: 33 })).valid).toBe(false);
    // The wizard refuses at the same ceiling the API does: 17 was accepted here
    // and rejected on submit while the bound was written down twice.
    expect(validateDelivery(state({ maxParallel: 17 })).valid).toBe(false);
    expect(validateDelivery(state({ maxParallel: 16 })).valid).toBe(true);
    expect(validateDelivery(state({ overflow: 'wait', maxQueueDepth: 0 })).valid).toBe(false);
    expect(validateDelivery(state({ timeoutSeconds: 4 })).valid).toBe(false);
    expect(validateDelivery(state({ timeoutSeconds: 601 })).valid).toBe(false);
    expect(validateDelivery(state()).valid).toBe(true);
  });

  it('ignores the queue depth when nothing queues', () => {
    expect(validateDelivery(state({ overflow: 'refuse', maxQueueDepth: 0 })).valid).toBe(true);
  });

  it('explains what is missing', () => {
    expect(validateTarget(state({ agentTypeId: '' })).hint).toBeTruthy();
  });

  it('never blocks the review step', () => {
    const review = SHARED_STEPS.find((s) => s.id === 'review')!;
    expect(review.validate(state({ name: '' }), CONTEXT).valid).toBe(true);
  });
});

describe('toDraft', () => {
  it('sends a queue size only with Wait, which is where it is shown', () => {
    const typed = { maxQueueDepth: 900 };
    expect(validateDelivery(state({ ...typed, overflow: 'wait' })).valid).toBe(false);
    for (const overflow of ['refuse', 'replace'] as const) {
      expect(validateDelivery(state({ ...typed, overflow })).valid).toBe(true);
      expect(toDraft(TRIGGER_KINDS.webhook, state({ ...typed, overflow }))).not.toHaveProperty(
        'maxQueueDepth',
      );
    }
    expect(
      toDraft(TRIGGER_KINDS.webhook, state({ overflow: 'wait', maxQueueDepth: 64 })).maxQueueDepth,
    ).toBe(64);
  });

  it('takes no timeout typed for a run into a message, whose step does not show it', () => {
    const typed = state({ timeoutSeconds: 9999, idleTimeoutSecs: 1 });
    expect(validateDelivery(typed).valid).toBe(false);
    const message = { ...typed, sendsMessage: true };
    expect(validateDelivery(message).valid).toBe(true);
    const draft = toDraft(TRIGGER_KINDS.webhook, message);
    expect(draft.timeoutSeconds).toBe(30);
    expect(draft).not.toHaveProperty('idleTimeoutSecs');
  });

  it('carries the existing source and event type for a webhook', () => {
    const draft = toDraft(
      TRIGGER_KINDS.webhook,
      state({ sourceChoice: 'src-1', eventType: 'push' }),
    );
    expect(draft.kind).toBe('webhook');
    expect(draft.source).toEqual({ existingId: 'src-1' });
    expect(draft.eventType).toBe('push');
    expect(draft.schedule).toBeUndefined();
    expect(draft.manualInputs).toBeUndefined();
  });

  it('asks for a new source when one was requested', () => {
    const draft = toDraft(
      TRIGGER_KINDS.webhook,
      state({
        sourceChoice: NEW_SOURCE,
        newSourceName: ' acme ',
        newSourceProvider: 'alertmanager',
      }),
    );
    expect(draft.source).toEqual({ newName: 'acme', provider: 'alertmanager' });
  });

  it.each([
    ['event', 'routed'],
    ['scheduled', 'routed'],
  ] as const)('routes a %s trigger set to let keelgate choose: %s', (kind, targetKind) => {
    const draft = toDraft(
      TRIGGER_KINDS[kind],
      state({ routing: { ...DEFAULT_ROUTING, mode: 'decision', candidateIds: ['at-1'] } }),
    );
    expect(draft.targetKind).toBe(targetKind);
  });

  it('derives the cron for a scheduled trigger', () => {
    const draft = toDraft(
      TRIGGER_KINDS.scheduled,
      state({ freq: 'daily', time: '02:00', timezone: 'UTC', catchUp: true }),
    );
    expect(draft.schedule).toEqual({
      cronExpression: '0 2 * * *',
      timezone: 'UTC',
      catchUp: true,
    });
  });

  it('carries only labelled inputs for a manual trigger', () => {
    const draft = toDraft(
      TRIGGER_KINDS.manual,
      state({ fields: [field({ id: 'a', label: 'Question' }), field({ id: 'b', label: '' })] }),
    );
    expect(draft.manualInputs).toEqual([
      { name: 'question', label: 'Question', type: 'text', required: true },
    ]);
  });

  it('folds the filter rows into matchCondition', () => {
    const draft = toDraft(
      TRIGGER_KINDS.webhook,
      state({
        filters: [
          { field: 'action', values: 'opened | synchronize' },
          { field: 'pr.base_ref', values: 'main' },
        ],
      }),
    );
    expect(draft.matchCondition).toEqual({
      action: ['opened', 'synchronize'],
      'pr.base_ref': ['main'],
    });
  });

  it('stores a chat command as a webhook trigger', () => {
    const draft = toDraft(
      TRIGGER_KINDS.chat,
      state({ sourceChoice: 'src-chat', eventType: 'mention' }),
    );
    expect(draft.kind).toBe('webhook');
    expect(draft.source).toEqual({ existingId: 'src-chat' });
    expect(draft.eventType).toBe('mention');
  });

  it('omits matchCondition entirely when no filter is set', () => {
    const draft = toDraft(TRIGGER_KINDS.webhook, state({ filters: [] }));
    expect(draft.matchCondition).toBeUndefined();
    expect('matchCondition' in draft).toBe(false);
  });
});

describe('sender restriction', () => {
  it('splits the ids on commas and whitespace, dropping blanks and repeats', () => {
    expect(splitIds(' octocat, hubot\noctocat,, ')).toEqual(['octocat', 'hubot']);
  });

  it('sends ids and roles, and nothing when both are empty', () => {
    expect(senderRestrictionFrom({ ids: 'U012AB3CD', roles: [] })).toEqual({
      ids: ['U012AB3CD'],
      roles: [],
    });
    expect(senderRestrictionFrom({ ids: '', roles: ['OWNER'] })).toEqual({
      ids: [],
      roles: ['OWNER'],
    });
    expect(senderRestrictionFrom({ ids: ' ', roles: [] })).toBeUndefined();
  });
});

describe('splitFilterValues', () => {
  it('splits on the pipe and trims', () => {
    expect(splitFilterValues('opened | synchronize')).toEqual(['opened', 'synchronize']);
  });

  it('drops empties, so a trailing pipe mid-typing is not a value', () => {
    expect(splitFilterValues('opened |')).toEqual(['opened']);
    expect(splitFilterValues('  ')).toEqual([]);
  });
});

describe('matchConditionFrom', () => {
  it('folds rows into the backend shape', () => {
    expect(
      matchConditionFrom([
        { field: 'action', values: 'opened | synchronize' },
        { field: 'pr.base_ref', values: 'main' },
      ]),
    ).toEqual({ action: ['opened', 'synchronize'], 'pr.base_ref': ['main'] });
  });

  it('is undefined when nothing is set, not an empty condition', () => {
    expect(matchConditionFrom([])).toBeUndefined();
    expect(matchConditionFrom([{ field: '', values: '' }])).toBeUndefined();
  });

  it('leaves contains rows out of the exact condition', () => {
    expect(
      matchConditionFrom([{ field: 'comment.body', operator: 'contains', values: '@keelgate' }]),
    ).toBeUndefined();
    expect(
      matchContainsFrom([
        { field: 'action', values: 'created' },
        { field: 'comment.body', operator: 'contains', values: '@keelgate | @Keelgate-Agent' },
      ]),
    ).toEqual({ 'comment.body': ['@keelgate', '@Keelgate-Agent'] });
  });

  it('ignores a half-written row rather than sending a broken clause', () => {
    expect(matchConditionFrom([{ field: 'action', values: '' }])).toBeUndefined();
    expect(matchConditionFrom([{ field: '', values: 'opened' }])).toBeUndefined();
  });

  it('treats a field named like an object member as an ordinary key', () => {
    const condition = matchConditionFrom([{ field: '__proto__', values: 'x' }]);
    expect(Object.keys(condition ?? {})).toEqual(['__proto__']);
  });

  it('drops a value repeated across rows for one field', () => {
    expect(
      matchConditionFrom([
        { field: 'action', values: 'opened' },
        { field: 'action', values: 'closed | opened' },
      ]),
    ).toEqual({ action: ['opened', 'closed'] });
  });

  it('merges repeated fields, since a clause is a set of alternatives', () => {
    expect(
      matchConditionFrom([
        { field: 'action', values: 'opened' },
        { field: 'action', values: 'closed' },
      ]),
    ).toEqual({ action: ['opened', 'closed'] });
  });
});

describe('validateFilters', () => {
  it('passes on no filters and on complete ones', () => {
    expect(validateFilters([]).valid).toBe(true);
    expect(validateFilters([{ field: 'action', values: 'opened' }]).valid).toBe(true);
  });

  it('blocks a half-written filter, which would silently do nothing', () => {
    const noValues = validateFilters([{ field: 'action', values: '' }]);
    expect(noValues.valid).toBe(false);
    expect(noValues.hint).toBe('Finish or remove the empty filter');

    expect(validateFilters([{ field: '', values: 'opened' }]).valid).toBe(false);
    const unnamed = { field: '', pattern: 'commonLabels.<name>', patternName: '', values: '' };
    expect(validateFilters([unnamed]).valid).toBe(false);
  });

  it('blocks a typed field that is not a dotted path', () => {
    expect(validateFilters([{ field: 'data..state', values: 'open' }])).toEqual({
      valid: false,
      hint: 'data..state is not a field path. Use dotted names, such as data.issue.title, and quotes around a name that holds a dot: data."incident.status".',
    });
    expect(validateFilters([{ field: 'data.issue_2.state', values: 'open' }]).valid).toBe(true);
  });
});

describe('describeMatchCondition', () => {
  it('reads as the condition it composes', () => {
    expect(
      describeMatchCondition([
        { field: 'action', values: 'opened | synchronize' },
        { field: 'pr.base_ref', values: 'main' },
      ]),
    ).toBe('action=opened|synchronize, pr.base_ref=main');
  });

  it('is null when there is nothing to say', () => {
    expect(describeMatchCondition([])).toBeNull();
  });

  it('spells out contains rows', () => {
    expect(
      describeMatchCondition([
        { field: 'action', values: 'created' },
        { field: 'comment.body', operator: 'contains', values: '@keelgate-agent' },
      ]),
    ).toBe('action=created, comment.body contains @keelgate-agent');
  });
});

describe('parallelWord', () => {
  it('reads as prose at both ends', () => {
    expect(parallelWord(1)).toBe('One at a time');
    expect(parallelWord(4)).toBe('Up to 4 at once');
  });
});

describe('admissionSummary', () => {
  const text = (...args: Parameters<typeof admissionSummary>) =>
    summaryText(admissionSummary(...args));

  it('names all three bounds when deliveries queue', () => {
    expect(
      text(
        state({ maxParallel: 6, overflow: 'wait', maxQueueDepth: 64, timeoutSeconds: 120 }),
        'webhook',
      ),
    ).toBe(
      'Up to 6 runs at once. Up to 64 more wait in order, and each has 120 seconds to start once admitted.',
    );
  });

  it('bolds the figures', () => {
    const strong = admissionSummary(
      state({ maxParallel: 6, overflow: 'wait', maxQueueDepth: 64, timeoutSeconds: 120 }),
      'webhook',
    )
      .filter((s) => s.strong)
      .map((s) => s.text);
    expect(strong).toEqual(['6', '64', '120 seconds']);
  });

  it('does not claim a queue bound under replace, where nothing queues up', () => {
    const sentence = text(
      state({ maxParallel: 6, overflow: 'replace', maxQueueDepth: 32, timeoutSeconds: 120 }),
      'webhook',
    );
    expect(sentence).toBe(
      "Up to 6 runs at once. While they're busy, one event waits and a newer one replaces it. Each admitted event has 120 seconds to start.",
    );
    expect(sentence).not.toContain('32');
  });

  it('reads in the singular at one run', () => {
    expect(
      text(
        state({ maxParallel: 1, overflow: 'replace', maxQueueDepth: 32, timeoutSeconds: 120 }),
        'scheduled',
      ),
    ).toBe(
      "1 run at a time. While it's busy, one event waits and a newer one replaces it. Each admitted event has 120 seconds to start.",
    );
  });

  it('counts waiting deliveries toward the ceiling under refuse, without a queue bound', () => {
    const sentence = text(
      state({ maxParallel: 6, overflow: 'refuse', maxQueueDepth: 32, timeoutSeconds: 120 }),
      'webhook',
    );
    expect(sentence).toBe(
      'Up to 6 at once, counting any still waiting to start. Any more are turned away and recorded as dropped. Each has 120 seconds to start.',
    );
    expect(sentence).not.toContain('32');
  });

  it('promises a 429 only where there is a caller to answer', () => {
    // Only a manual fire is synchronous. A webhook or scheduled arrival beyond
    // the limit is recorded as dropped, so claiming a 429 would be a lie.
    for (const kind of ['webhook', 'scheduled'] as const) {
      const sentence = text(state({ overflow: 'refuse' }), kind);
      expect(sentence).not.toContain('429');
      expect(sentence).toContain('recorded as dropped');
    }
    expect(text(state({ maxParallel: 6, overflow: 'refuse', timeoutSeconds: 120 }), 'manual')).toBe(
      'Up to 6 at once, counting any still waiting to start. Any more fires are refused with an error (429). Each has 120 seconds to start.',
    );
  });

  it('says the timeout bounds starting, not running', () => {
    for (const overflow of ['wait', 'replace', 'refuse'] as const) {
      expect(text(state({ overflow, timeoutSeconds: 90 }), 'webhook')).toContain('90 seconds');
      expect(text(state({ overflow, timeoutSeconds: 90 }), 'webhook')).toContain('to start');
    }
  });
});

const on = (key: string, window: string) => ({ enabled: true, key, window });

describe('validateCoalesce', () => {
  it('accepts off, whatever the fields hold', () => {
    expect(validateCoalesce({ enabled: false, key: '', window: '999' })).toBeUndefined();
  });

  it('accepts a key with a window in range', () => {
    expect(validateCoalesce(on('{{ pr.number }}', '1'))).toBeUndefined();
    expect(validateCoalesce(on('{{ pr.number }}', '300'))).toBeUndefined();
  });

  it('needs both when on', () => {
    expect(validateCoalesce(on('k', ''))).toMatch(/window/i);
    expect(validateCoalesce(on('', '30'))).toMatch(/key/i);
    expect(validateCoalesce(on('  ', '30'))).toMatch(/key/i);
  });

  it('bounds the window to 1..300 whole seconds', () => {
    expect(validateCoalesce(on('k', '0'))).toMatch(/1 to 300/);
    expect(validateCoalesce(on('k', '301'))).toMatch(/1 to 300/);
    expect(validateCoalesce(on('k', '1.5'))).toMatch(/1 to 300/);
    expect(validateCoalesce(on('k', 'abc'))).toMatch(/1 to 300/);
  });

  it('bounds the key to 256 bytes, not characters', () => {
    expect(validateCoalesce(on('a'.repeat(256), '30'))).toBeUndefined();
    expect(validateCoalesce(on('a'.repeat(257), '30'))).toMatch(/256 bytes/);
    expect(validateCoalesce(on('é'.repeat(129), '30'))).toMatch(/256 bytes/);
  });
});

describe('coalesceErrors', () => {
  it('reports each field on its own', () => {
    expect(coalesceErrors(on('a'.repeat(257), '0'))).toEqual({
      key: 'Key must be at most 256 bytes.',
      window: 'Window must be a whole number from 1 to 300 seconds.',
    });
    expect(coalesceErrors(on('k', '30'))).toEqual({});
  });
});

describe('coalesceFrom', () => {
  it('is undefined when off or invalid', () => {
    expect(coalesceFrom({ enabled: false, key: 'k', window: '30' })).toBeUndefined();
    expect(coalesceFrom(on('k', ''))).toBeUndefined();
    expect(coalesceFrom(on('k', '999'))).toBeUndefined();
  });

  it('trims the key and parses the window', () => {
    expect(coalesceFrom(on(' k ', ' 30 '))).toEqual({ key: 'k', windowSeconds: 30 });
  });
});

describe('coalesce in the wizard state', () => {
  it('starts off', () => {
    const s = state();
    expect(s.coalesceEnabled).toBe(false);
    expect(s.coalesceKey).toBe('');
    expect(s.coalesceWindow).toBe('');
  });

  it('blocks the delivery step when on without a window under wait', () => {
    const v = validateDelivery(
      state({ coalesceEnabled: true, coalesceKey: 'k', coalesceWindow: '' }),
    );
    expect(v.valid).toBe(false);
    expect(v.hint).toMatch(/window/i);
  });

  it('ignores coalesce fields under replace', () => {
    expect(
      validateDelivery(state({ overflow: 'replace', coalesceEnabled: true, coalesceKey: 'k' }))
        .valid,
    ).toBe(true);
  });

  it('puts coalesce on a webhook draft only when on', () => {
    const set = { coalesceKey: 'k', coalesceWindow: '30' };
    const draft = toDraft(TRIGGER_KINDS.webhook, state({ ...set, coalesceEnabled: true }));
    expect(draft.coalesce).toEqual({ key: 'k', windowSeconds: 30 });
    expect('coalesce' in toDraft(TRIGGER_KINDS.webhook, state(set))).toBe(false);
  });

  it('drops coalesce from a webhook draft when overflow is not wait', () => {
    const draft = toDraft(
      TRIGGER_KINDS.webhook,
      state({ overflow: 'replace', coalesceEnabled: true, coalesceKey: 'k', coalesceWindow: '30' }),
    );
    expect('coalesce' in draft).toBe(false);
  });

  it('never puts coalesce on scheduled or manual drafts', () => {
    const set = { coalesceEnabled: true, coalesceKey: 'k', coalesceWindow: '30' };
    expect('coalesce' in toDraft(TRIGGER_KINDS.scheduled, state(set))).toBe(false);
    expect('coalesce' in toDraft(TRIGGER_KINDS.manual, state(set))).toBe(false);
  });
});

describe('following alerts', () => {
  const sources: TriggerWizardSource[] = [
    { id: 'src-a', name: 'datadog-prod', provider: 'alert', category: 'alert' },
    { id: 'src-g', name: 'anything', provider: 'generic', category: 'webhook' },
  ];
  const draft = (overrides: Partial<WizardState>) =>
    toDraft(
      TRIGGER_KINDS.webhook,
      state({ sourceChoice: 'src-a', eventType: 'alert.firing', ...overrides }),
      sources,
    );

  it('tells the run by default, for a source that exists and for a new one', () => {
    expect(draft({}).alertOver).toBe('tell');
    expect(draft({ alertOver: 'cancel' }).alertOver).toBe('cancel');
    expect(draft({ sourceChoice: NEW_SOURCE, newSourceProvider: 'alertmanager' }).alertOver).toBe(
      'tell',
    );
  });

  it.each([
    ['another event', { eventType: 'alert.resolved' }],
    ['a source that is no alert tool', { sourceChoice: 'src-g' }],
    ['a new source that is none', { sourceChoice: NEW_SOURCE, newSourceProvider: 'generic' }],
    ['a message', { sendsMessage: true }],
    ['another overflow', { overflow: 'replace' as const }],
    ['the switch turned off', { alertOver: '' as const }],
  ])('leaves the setting out for %s', (_, overrides) => {
    expect(draft(overrides)).not.toHaveProperty('alertOver');
  });

  it('coalesces by the key of the alert, whatever was typed', () => {
    const on = { coalesceEnabled: true, coalesceKey: '', coalesceWindow: '30' };
    const alerts = { sourceChoice: 'src-a', eventType: 'alert.firing' };
    expect(draft(on).coalesce).toEqual({ key: '{{ alert.key }}', windowSeconds: 30 });
    expect(validateDelivery(state({ ...alerts, ...on }), sources).valid).toBe(true);
    expect(validateDelivery(state({ ...alerts, ...on, alertOver: '' }), sources).valid).toBe(false);
  });
});

describe('validateDelivery chat coalesce key', () => {
  const chat = {
    coalesceEnabled: true,
    coalesceWindow: '10',
    eventFields: ['text', 'conversation.id', 'thread.id', 'meta.source'],
  };

  it('names a coalesce key placeholder that is not a chat field', () => {
    expect(
      validateDelivery(state({ ...chat, coalesceKey: '{{ channel }}:{{ thread.id }}' })),
    ).toEqual({
      valid: false,
      hint: 'channel is not a field of this message. Use a chat field such as {{ conversation.id }}.',
    });
  });

  it('passes a key of chat fields', () => {
    expect(
      validateDelivery(state({ ...chat, coalesceKey: '{{ conversation.id }}:{{ thread.id }}' }))
        .valid,
    ).toBe(true);
  });

  it('ignores the key when coalescing is off or the kind does not check fields', () => {
    expect(
      validateDelivery(state({ ...chat, coalesceEnabled: false, coalesceKey: '{{ channel }}' }))
        .valid,
    ).toBe(true);
    expect(
      validateDelivery(state({ ...chat, eventFields: null, coalesceKey: '{{ channel }}' })).valid,
    ).toBe(true);
  });
});

describe('initialState on a generic source', () => {
  const generic = (config: Record<string, unknown>): TriggerWizardSource => ({
    id: 'src-gen',
    name: 'linear',
    provider: 'generic',
    category: 'webhook',
    config,
  });

  it('starts on webhook when the source has no event type location', () => {
    const state = initialState(TRIGGER_KINDS.webhook, [
      generic({ verification: { method: 'bearer' } }),
    ]);
    expect(state.eventType).toBe('webhook');
  });

  it('starts empty when the source reads the event type from the delivery', () => {
    const state = initialState(TRIGGER_KINDS.webhook, [
      generic({ verification: { method: 'bearer' }, event_type: { path: 'type' } }),
    ]);
    expect(state.eventType).toBe('');
  });
});

describe('a message in place of a run', () => {
  const base = { ...initialState(TRIGGER_KINDS.event, []), name: 'tell', eventType: 'e.v1' };
  const slack = { ...EMPTY_MESSAGE, integration: 'team-slack', slackChannel: 'C0123ABCD' };

  it('needs a text only when it starts a run', () => {
    const step = TRIGGER_KINDS.event.steps[0]!;
    expect(step.validate(base, {} as never).valid).toBe(false);
    expect(step.validate({ ...base, sendsMessage: true }, {} as never).valid).toBe(true);
  });

  it.each([
    ['an integration', { ...slack, integration: '' }, /integration/],
    ['a channel id', { ...slack, slackChannel: '#general' }, /id of the channel/],
    ['an address', { ...EMPTY_MESSAGE, channel: 'webhook' as const }, /Enter the address/],
    ['https', { ...EMPTY_MESSAGE, channel: 'webhook' as const, url: 'http://a.b' }, /https/],
  ])('asks for %s', (_, draft, hint) => {
    expect(messageHint(draft)).toMatch(hint);
  });

  it('keeps a stored address while the field is empty', () => {
    expect(messageHint({ ...EMPTY_MESSAGE, channel: 'webhook' }, true)).toBeUndefined();
    expect(messageHint(slack)).toBeUndefined();
  });

  it('drafts no agent, no routing and no second run', () => {
    const draft = toDraft(TRIGGER_KINDS.event, {
      ...base,
      sendsMessage: true,
      message: { ...slack, url: 'https://left.over' },
      agentTypeId: 'at-1',
      runAgainOnLoss: true,
      routing: { ...base.routing, mode: 'decision' },
    });
    expect(draft).toMatchObject({
      targetKind: 'message',
      agentTypeId: '',
      runAgainOnLoss: false,
      message: { channel: 'slack', integration: 'team-slack', slack_channel: 'C0123ABCD' },
    });
    expect(draft).not.toHaveProperty('routing');
    expect(draft.message).not.toHaveProperty('url');
  });
});
