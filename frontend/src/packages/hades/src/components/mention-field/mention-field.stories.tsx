import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { MentionChip } from './mention-chip';
import {
  MentionField,
  type MentionFieldHandle,
  type MentionFieldProps,
  type MentionGroup,
} from './mention-field';
import { EMPTY_MENTION_VALUE, type MentionFieldValue } from './mention-model';

const GROUPS: MentionGroup[] = [
  {
    id: 'skill',
    heading: 'Skills',
    items: [
      { id: 'skill:review', label: 'code-review', icon: 'file-code', detail: 'engineering' },
      { id: 'skill:release', label: 'release-notes', icon: 'file-code', detail: 'engineering' },
    ],
  },
  {
    id: 'object',
    heading: 'Issues and pull requests',
    items: [
      { id: 'object:218', label: 'web-app#218', icon: 'git-branch', detail: 'acme/web-app' },
      {
        id: 'object:12',
        label: 'billing#12',
        icon: 'git-branch',
        unavailable: 'This agent has no access to this repository',
      },
    ],
  },
  { id: 'repository', heading: 'Repositories', items: [], notice: 'GitLab did not answer' },
];

const search = async (query: string) =>
  GROUPS.map((group) => ({
    ...group,
    items: group.items.filter((item) => item.label.includes(query.toLowerCase())),
  }));

const TAGGED: MentionFieldValue = {
  text: 'Dùng @code-review cho @web-app#218, rồi viết ghi chú bằng @release-notes',
  mentions: [
    { id: 'skill:review', label: 'code-review', icon: 'file-code', start: 5 },
    { id: 'object:218', label: 'web-app#218', icon: 'git-branch', start: 22 },
    { id: 'skill:release', label: 'release-notes', icon: 'file-code', start: 58 },
  ],
};

function Demo({
  initial = EMPTY_MENTION_VALUE,
  open = false,
  ...props
}: Partial<MentionFieldProps> & { initial?: MentionFieldValue; open?: boolean }) {
  const [value, setValue] = React.useState(initial);
  const field = React.useRef<MentionFieldHandle>(null);
  React.useEffect(() => {
    if (open) field.current?.openList();
  }, [open]);
  return (
    <div className="w-[min(36rem,90vw)] rounded-lg bg-surface p-3 shadow-elevated">
      <MentionField
        ref={field}
        aria-label="Message"
        placeholder="Describe the task. Type @ to tag."
        value={value}
        onChange={setValue}
        onSearch={search}
        {...props}
      />
    </div>
  );
}

const meta: Meta<typeof MentionField> = {
  title: 'Hades/Molecules/MentionField',
  component: MentionField,
  tags: ['autodocs'],
  parameters: { layout: 'centered' },
};

export default meta;
type Story = StoryObj<typeof MentionField>;

export const Default: Story = { render: () => <Demo /> };

export const Tagged: Story = { render: () => <Demo initial={TAGGED} /> };

export const ListOpen: Story = { render: () => <Demo open /> };

export const Loading: Story = {
  render: () => <Demo open onSearch={() => new Promise(() => {})} />,
};

export const SearchFailed: Story = {
  render: () => <Demo open onSearch={() => Promise.reject(new Error('offline'))} />,
};

export const RefusedTag: Story = {
  render: () => (
    <Demo
      initial={{
        ...TAGGED,
        mentions: TAGGED.mentions.map((tag, i) =>
          i === 1 ? { ...tag, invalid: 'This agent has no access to this repository' } : tag,
        ),
      }}
    />
  ),
};

export const Disabled: Story = { render: () => <Demo initial={TAGGED} disabled /> };

/** The tags of a sent message. */
export const Chips: Story = {
  render: () => (
    <p className="max-w-xl text-sm leading-[1.6] text-foreground">
      Dùng <MentionChip label="code-review" icon="file-code" /> cho{' '}
      <MentionChip
        label="web-app#218"
        icon="git-branch"
        asChild={<a href="https://github.com/acme/web-app/pull/218" />}
      />{' '}
      rồi báo lại cho <MentionChip label="Release bot" />.
    </p>
  ),
};
