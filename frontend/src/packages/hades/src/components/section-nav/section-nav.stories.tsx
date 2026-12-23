import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Card } from '../card/card';
import { Stack } from '../layout/stack';
import { Heading, Text } from '../typography/typography';
import { SectionNav } from './section-nav';
import type { SectionNavSection } from './section-nav';

/**
 * The list of sections beside their content, as in a Configure dialog. Sections open in any
 * order; for ordered steps use `Wizard`. On a narrow screen it is a select above the content.
 */
const meta: Meta<typeof SectionNav> = {
  title: 'Hades/Molecules/SectionNav',
  component: SectionNav,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
};

export default meta;
type Story = StoryObj<typeof SectionNav>;

const SECTIONS: SectionNavSection[] = [
  { id: 'identity', title: 'Identity', icon: 'user' },
  { id: 'behaviour', title: 'Behaviour', icon: 'bot' },
  { id: 'tools', title: 'Tools & access', icon: 'wrench' },
  { id: 'guardrails', title: 'Guardrails', icon: 'shield' },
  { id: 'danger', title: 'Delete agent', icon: 'trash', tone: 'danger' },
];

function Demo({ sections }: { sections: SectionNavSection[] }) {
  const [current, setCurrent] = React.useState('behaviour');
  return (
    <Card>
      <Stack direction={{ base: 'vertical', lg: 'horizontal' }} gap="none">
        <SectionNav label="Sections" sections={sections} current={current} onSelect={setCurrent} />
        <Stack padding="relaxed" gap="snug">
          <Heading variant="subsection">{sections.find((s) => s.id === current)?.title}</Heading>
          <Text size="supporting" color="muted">
            The content of the section.
          </Text>
        </Stack>
      </Stack>
    </Card>
  );
}

export const Overview: Story = { render: () => <Demo sections={SECTIONS} /> };

/** A dot marks unsaved changes, a warning sign a value that was refused. */
export const UnsavedAndRefused: Story = {
  render: () => (
    <Demo
      sections={SECTIONS.map((s) => ({
        ...s,
        dirty: s.id === 'identity',
        invalid: s.id === 'tools',
      }))}
    />
  ),
};
