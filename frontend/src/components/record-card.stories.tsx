import type { Meta, StoryObj } from '@storybook/react';
import { Button, Stack, StatusDot, Text, Toggle } from '@keelgate/hades';
import { RecordCard, RecordCardList } from './record-card';
import { PHONE } from './story-viewports';

/**
 * RecordCard
 *
 * One table row for a screen too narrow for the table's columns. It is drawn flat; the rows of a
 * list share one card.
 */
const meta: Meta<typeof RecordCard> = {
  title: 'App/Molecules/RecordCard',
  component: RecordCard,
  tags: ['autodocs'],
  parameters: { layout: 'padded', ...PHONE.parameters },
  globals: PHONE.globals,
  args: {
    title: 'nightly-dependency-audit',
    subtitle: 'Schedule, every day at 02:00',
    trailing: (
      <Stack direction="horizontal" align="center" gap="snug">
        <StatusDot status="healthy" size="sm" aria-hidden />
        <Text size="caption">Active</Text>
      </Stack>
    ),
    fields: [
      { label: 'Last fired', value: '4 minutes ago' },
      { label: 'Success', value: '98%' },
    ],
  },
};
export default meta;
type Story = StoryObj<typeof RecordCard>;

/** A row on its own, in the card it shares with its neighbours. */
const inList: NonNullable<Story['decorators']> = [
  (Story) => (
    <RecordCardList>
      <Story />
    </RecordCardList>
  ),
];

export const Default: Story = { decorators: inList };

/** The whole row opens the record. */
export const Interactive: Story = {
  decorators: inList,
  args: { onClick: () => {}, label: 'View details for nightly-dependency-audit' },
};

/** Its controls stand above the button that opens the row, and take their own taps. */
export const WithControls: Story = {
  decorators: inList,
  args: {
    ...Interactive.args,
    trailing: <Toggle checked onChange={() => {}} aria-label="Disable nightly-dependency-audit" />,
    footer: (
      <Button variant="outline" size="sm">
        Run now
      </Button>
    ),
  },
};

export const LongIdentifier: Story = {
  decorators: inList,
  args: {
    mono: true,
    title: 'agent:ten_8f3a21/nightly-dependency-audit-runner-for-every-repository-v2',
  },
};

export const WithFooter: Story = {
  decorators: inList,
  args: {
    footer: (
      <Button variant="outline" size="lg">
        Disable
      </Button>
    ),
  },
};

export const List: Story = {
  render: (args) => (
    <RecordCardList>
      <RecordCard {...args} />
      <RecordCard {...args} title="release-notes" />
      <RecordCard {...args} title="triage-bot" />
    </RecordCardList>
  ),
};
