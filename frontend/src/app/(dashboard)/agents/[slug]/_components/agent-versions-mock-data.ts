/** Mock versions of the Code Reviewer, as GET /api/agents/types/{typeId}/configurations answers. */
import type {
  AgentConfiguration,
  AgentConfigurationsResponse,
  ConfigChange,
  RestoredConfiguration,
} from '@keelgate/shared/api';
import { CODE_REVIEWER, DAY, ago } from '../../_components/agents-mock-data';

const NOW = CODE_REVIEWER.system_prompt;

export const INSTRUCTIONS_CHANGE: ConfigChange = {
  field: 'instructions',
  before: NOW.split('\n')
    .filter((line) => !line.startsWith('Never approve'))
    .join('\n')
    .replace('a concrete problem and a fix', 'a problem'),
  after: NOW,
};

export const SKILLS_CHANGE: ConfigChange = {
  field: 'skills',
  added: [
    'partner-skills:skills/systematic-debugging@9d1c4e2f7a',
    'mattpocock-skills:skills/code-review@3f2a9c1e0b',
  ],
  removed: [
    'mattpocock-skills:skills/code-review@77ab01c2d3',
    'anthropic-skills:skills/docx@a1b2c3d4e5',
  ],
};

export const MODEL_CHANGE: ConfigChange = {
  field: 'model',
  before: 'anthropic/claude-haiku-4-5',
  after: 'anthropic/claude-sonnet-4-6',
};

const version = (over: Partial<AgentConfiguration>): AgentConfiguration => ({
  digest: 'd1',
  kept: true,
  first_run_at: ago(3 * DAY),
  last_run_at: ago(DAY / 12),
  runs: 14,
  model: 'anthropic/claude-sonnet-4-6',
  comparable: true,
  first: false,
  changes: [],
  in_use: false,
  ...over,
});

export const VERSIONS: AgentConfiguration[] = [
  version({ digest: 'd5', in_use: true, changes: [INSTRUCTIONS_CHANGE, SKILLS_CHANGE] }),
  version({
    digest: 'd4',
    first_run_at: ago(9 * DAY),
    last_run_at: ago(3 * DAY),
    runs: 31,
    changes: [
      MODEL_CHANGE,
      { field: 'reasoning_effort', after: 'high' },
      { field: 'environments', added: ['env_node'] },
    ],
  }),
  version({
    digest: 'd3',
    first_run_at: ago(12 * DAY),
    last_run_at: ago(9 * DAY),
    runs: 1,
    model: 'anthropic/claude-haiku-4-5',
    changes: [
      {
        field: 'connectors',
        added: ['github-example-org pulls:write on example-org/platform'],
        removed: ['github-example-org contents:write on example-org/platform'],
      },
      { field: 'hosts', removed: ['pkg.go.dev'] },
    ],
  }),
  version({
    digest: 'd1',
    first_run_at: ago(33 * DAY),
    last_run_at: ago(12 * DAY),
    runs: 58,
    model: 'anthropic/claude-haiku-4-5',
    comparable: false,
    first: true,
  }),
];

/** The versions with two from before their content was kept. */
export const NOT_KEPT: AgentConfiguration[] = [
  ...VERSIONS.slice(0, 2),
  version({
    digest: 'd3',
    first_run_at: ago(12 * DAY),
    last_run_at: ago(9 * DAY),
    runs: 6,
    model: 'anthropic/claude-haiku-4-5',
    comparable: false,
  }),
  version({
    digest: 'd2',
    kept: false,
    first_run_at: ago(33 * DAY),
    last_run_at: ago(12 * DAY),
    runs: 58,
    model: '',
    comparable: false,
    first: true,
  }),
];

export const versionsOf = (
  configurations: AgentConfiguration[],
  can_restore = true,
): AgentConfigurationsResponse => ({ configurations, can_restore, limit: 20 });

export const RESTORED: RestoredConfiguration = {
  digest: 'd3',
  restored: ['instructions', 'model', 'reasoning_effort'],
  not_restored: ['skills', 'environments'],
};
