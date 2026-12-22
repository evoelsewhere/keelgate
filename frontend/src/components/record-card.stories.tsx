import type { Meta, StoryObj } from '@storybook/react';
import { Button, Stack, StatusDot, Text } from '@keelgate/hades';
import { RecordCard, RecordCardList } from './record-card';
import { PHONE } from './story-viewports';

/**
 * RecordCard
 *
 * One table row as a card, for a screen too narrow for the table's columns.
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

export const Default: Story = {};

/** The whole card opens the record. */
export const Interactive: Story = {
  args: { onClick: () => {}, label: 'View details for nightly-dependency-audit' },
};

export const LongIdentifier: Story = {
  args: {
    mono: true,
    title: 'agent:ten_8f3a21/nightly-dependency-audit-runner-for-every-repository-v2',
  },
};

export const WithFooter: Story = {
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
