import type { Meta, StoryObj } from '@storybook/react';
import { Example, Option, OptionTable } from '../../docs/story-ui';
import { Stack } from '../layout/stack';
import { Text } from '../typography';
import { SectionLabel } from './section-label';

/**
 * SectionLabel
 *
 * A small label that names a block inside a dense panel. Use Heading when the
 * title needs to stand on its own.
 */
const meta: Meta<typeof SectionLabel> = {
  title: 'Hades/Atoms/SectionLabel',
  component: SectionLabel,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
};

export default meta;
type Story = StoryObj<typeof SectionLabel>;

export const Overview: Story = {
  render: () => (
    <div className="max-w-md space-y-8">
      <Example title="In a detail panel">
        <Stack gap="comfortable">
          <Stack gap="tight">
            <SectionLabel>Endpoint</SectionLabel>
            <Text size="caption" mono>
              https://api.example.com/v1/ingest/gh-main
            </Text>
          </Stack>
          <Stack gap="tight">
            <SectionLabel>Last delivery</SectionLabel>
            <Text size="caption" color="muted">
              4 minutes ago, 200 OK
            </Text>
          </Stack>
        </Stack>
      </Example>
    </div>
  ),
};

export const Options: Story = {
  render: () => (
    <div className="max-w-5xl">
      <OptionTable title="Options" note="Write the text in sentence case.">
        <Option name="default" use="The label of a block: 13px, medium, muted.">
          <SectionLabel>Active triggers</SectionLabel>
        </Option>
        <Option
          name='variant="overline"'
          use="10px capitals. For the account menu in the sidebar, nowhere else."
        >
          <SectionLabel variant="overline">Signed in as</SectionLabel>
        </Option>
        <Option
          name="sectionLabelVariants()"
          use="The same look as a class string, for places that cannot use the component."
        >
          <Text size="supporting" color="muted">
            Stat card labels use it.
          </Text>
        </Option>
      </OptionTable>
    </div>
  ),
};

/** A label longer than its panel wraps. */
export const LongText: Story = {
  render: () => (
    <div className="max-w-[12rem]">
      <SectionLabel>Resource before the delete of the last delivery attempt</SectionLabel>
    </div>
  ),
};

export const Phone: Story = {
  ...LongText,
  parameters: {
    viewport: {
      options: { phone: { name: 'Phone 375', styles: { width: '375px', height: '812px' } } },
    },
  },
  globals: { viewport: { value: 'phone' } },
};
