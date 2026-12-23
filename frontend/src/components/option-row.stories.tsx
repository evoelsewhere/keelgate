'use client';

import type { Meta, StoryObj } from '@storybook/react';
import { useState } from 'react';
import { Checkbox, RadioGroup, RadioGroupItem, Stack } from '@keelgate/hades';
import { OptionRow } from './option-row';
import { PHONE } from './story-viewports';

/**
 * OptionRow
 *
 * The one look of an option a person picks: a model, a connection, a server, a framework or a
 * bundle. The radio or checkbox is the only accent; the chosen row takes a neutral background. The
 * whole row is the target, and the control carries the keyboard.
 */
const meta: Meta<typeof OptionRow> = {
  title: 'App/Molecules/OptionRow',
  component: OptionRow,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
};
export default meta;
type Story = StoryObj<typeof OptionRow>;

const MODELS = [
  { id: 'anthropic/claude-sonnet-4-6', name: 'Claude Sonnet 4.6', price: '$3 / $15 per Mtok' },
  { id: 'anthropic/claude-haiku-4-5', name: 'Claude Haiku 4.5', price: '$1 / $5 per Mtok' },
  { id: 'openai/gpt-5-codex', name: 'GPT-5 Codex', price: undefined },
];

function Single() {
  const [chosen, setChosen] = useState(MODELS[0]!.id);
  return (
    <RadioGroup value={chosen} onValueChange={setChosen} aria-label="Model">
      <Stack gap="snug">
        {MODELS.map((m) => (
          <OptionRow
            key={m.id}
            title={m.name}
            detail={m.id}
            meta={m.price}
            selected={chosen === m.id}
            onSelect={() => setChosen(m.id)}
            control={<RadioGroupItem value={m.id} aria-label={m.name} />}
          />
        ))}
      </Stack>
    </RadioGroup>
  );
}

/** One choice: a radio group, moved through with the arrow keys. */
export const OneChoice: Story = { render: () => <Single /> };

const SERVERS = [
  { name: 'GitHub', detail: 'mcp:github:use', count: '3 of 12 tools' },
  { name: 'Slack', detail: 'mcp:slack:use', count: undefined },
  { name: 'Jira', detail: 'mcp:jira:use', count: undefined, unavailable: 'Not reachable' },
  {
    name: 'The production Kubernetes cluster of the platform team in the Sydney region',
    detail: 'mcp:kubernetes-production-platform-ap-southeast-2-with-a-very-long-slug:use',
    count: 'All 40 tools',
  },
];

function Many() {
  const [chosen, setChosen] = useState<string[]>(['GitHub']);
  const toggle = (name: string) =>
    setChosen((now) => (now.includes(name) ? now.filter((n) => n !== name) : [...now, name]));
  return (
    <Stack gap="snug">
      {SERVERS.map((s) => (
        <OptionRow
          key={s.name}
          title={s.name}
          detail={s.detail}
          meta={s.count}
          unavailable={s.unavailable}
          selected={chosen.includes(s.name)}
          onSelect={() => toggle(s.name)}
          control={
            <Checkbox
              checked={chosen.includes(s.name)}
              onChange={() => toggle(s.name)}
              aria-label={s.name}
            />
          }
        />
      ))}
    </Stack>
  );
}

/** Several choices, with a chosen one, one that cannot be reached and a long name. */
export const ManyChoices: Story = { render: () => <Many /> };

export const Phone: Story = { render: () => <Many />, ...PHONE };

export const Disabled: Story = {
  render: () => (
    <OptionRow
      title="Claude Sonnet 4.6"
      detail="anthropic/claude-sonnet-4-6"
      selected
      disabled
      control={<Checkbox checked disabled aria-label="Claude Sonnet 4.6" />}
    />
  ),
};
