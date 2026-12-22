import type { Meta, StoryObj } from '@storybook/react';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { TriggerList } from './trigger-list';
import { LONG_IDENTIFIER_TRIGGERS, PR_REVIEW_TRIGGER, SOURCES } from './triggers-mock-data';
import { EMPTY_TRIGGER_STATS } from '../_types/stats';
import type { TriggerRow } from '../_types';

/**
 * The trigger list on its own: a table where its columns fit, rows in one card below. Every row
 * is in one state, and triggers that need attention come first.
 */
const meta: Meta<typeof TriggerList> = {
  title: 'Pages/Triggers/Trigger list',
  component: TriggerList,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/triggers' } },
  },
  args: {
    window: '24h',
    sourceName: (id) => SOURCES.find((s) => s.id === id)?.name ?? id,
    onOpen: () => {},
    onToggle: () => {},
    canRunAgent: () => true,
    emptyMessage: 'No triggers yet.',
  },
  decorators: [dashboardPage()],
};
export default meta;
type Story = StoryObj<typeof TriggerList>;

const fired = { ...PR_REVIEW_TRIGGER.stats, lastFiredAt: new Date().toISOString() };

function row(id: string, name: string, overrides: Partial<TriggerRow> = {}): TriggerRow {
  return { ...PR_REVIEW_TRIGGER, id, name, stats: fired, ...overrides };
}

const EVERY_STATE: TriggerRow[] = [
  row('s1', 'review-opened-prs'),
  row('s2', 'recovered-after-failures', { stats: { ...fired, failed: 4 } }),
  row('s3', 'nightly-dependency-audit', { consecutiveFailures: 3 }),
  row('s4', 'answer-platform-questions', {
    enabled: false,
    autoPausedAt: new Date().toISOString(),
    consecutiveFailures: 10,
  }),
  row('s5', 'ci-failed-fixer', { sourceMissing: true, sourceId: '' }),
  row('s6', 'release-notes-draft', { enabled: false }),
  row('s7', 'linear-assign-to-coder', { stats: EMPTY_TRIGGER_STATS }),
  row('s8', 'declared-in-git', { declared: true, repository: 'github.com/example/platform' }),
];

export const EveryState: Story = { args: { triggers: EVERY_STATE } };

export const LongIdentifiers: Story = { args: { triggers: LONG_IDENTIFIER_TRIGGERS } };

/** The person may not run these agents: each switch is off limits and says why. */
export const NotAllowedToSwitch: Story = {
  args: { triggers: EVERY_STATE, canRunAgent: () => false },
};

export const Empty: Story = { args: { triggers: [] } };

export const FilteredToNothing: Story = {
  args: { triggers: [], filtered: true, onClearFilters: () => {} },
};

export const Phone: Story = {
  ...PHONE,
  parameters: { ...meta.parameters, ...PHONE.parameters },
  args: { triggers: EVERY_STATE },
};

export const Tablet: Story = {
  ...TABLET,
  parameters: { ...meta.parameters, ...TABLET.parameters },
  args: { triggers: EVERY_STATE },
};
