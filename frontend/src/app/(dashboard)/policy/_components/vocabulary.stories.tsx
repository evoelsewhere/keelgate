import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import VocabularyLoading from '../vocabulary/loading';
import { VocabularyTab } from './vocabulary-tab';
import { VOCABULARY } from './policy-mock-data';
import { policyParameters, withPolicy } from './policy-story-setup';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

const meta: Meta<typeof VocabularyTab> = {
  title: 'Pages/Policy/Vocabulary',
  component: VocabularyTab,
  parameters: { ...policyParameters('/policy/vocabulary') },
  decorators: withPolicy(),
  args: { initialScopes: VOCABULARY, initialError: null },
};

export default meta;
type Story = StoryObj<typeof VocabularyTab>;

export const Default: Story = {};

export const Empty: Story = {
  args: { initialScopes: [] },
};

export const LoadError: Story = {
  args: { initialScopes: [], initialError: 'policy-service unavailable (503)' },
};

/** The mcp resource chosen. */
export const FilteredByResourceType: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: /^mcp/ }));
  },
};

/** A search with no hits. */
export const NoMatches: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.type(
      await within(canvasElement).findByPlaceholderText('Search scopes…'),
      'zzz',
    );
  },
};

/** A scope and a description longer than a phone is wide, used by nothing. */
export const LongNames: Story = {
  args: {
    initialScopes: [
      {
        ...VOCABULARY[0]!,
        scope: 'agents:engineering-productivity-metrics-warehouse:deployment-frequency:delete',
        description:
          'Delete the deployment frequency figures of every team, with the incidents behind them and the deployments that started those incidents.',
        grant_count: 0,
        role_count: 0,
      },
      ...VOCABULARY,
    ],
  },
};

export const Loading: Story = { render: () => <VocabularyLoading /> };

/** At a phone's width (360 px): rows. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px). */
export const Tablet: Story = { ...TABLET };
