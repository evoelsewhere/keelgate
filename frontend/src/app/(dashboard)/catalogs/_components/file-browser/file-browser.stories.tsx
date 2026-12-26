'use client';

/** @tier 3 — catalogs-scoped. The file browser with each kind of file and state. */

import { useCallback, useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import type { SkillFile, SkillFileEntry } from '@keelgate/shared/api';
import { NESTED_SKILL, nestedSkillFile } from '../plugin-story-fixtures';
import { FileDiff } from '../file-diff';
import { FileBrowser, type FileBrowserProps } from './file-browser';

const SKILL_MD: SkillFileEntry = {
  path: 'SKILL.md',
  size: NESTED_SKILL.content.length,
  type: 'text',
};
const FILES = [SKILL_MD, ...NESTED_SKILL.files];

const LONG_TEXT = Array.from(
  { length: 12_000 },
  (_, i) => `def step_${i}(value):  # step ${i}\n    return value + ${i}`,
).join('\n');

type Args = Omit<FileBrowserProps, 'selected' | 'onSelect' | 'loadFile' | 'line'> & {
  start?: string;
  startLine?: number;
  answer?: 'wait' | 'fail';
};

function Browser({ start, startLine, answer, ...args }: Args) {
  const [at, setAt] = useState({ path: start, line: startLine });
  const loadFile = useCallback(
    async (path: string) => {
      if (answer === 'wait') return new Promise<never>(() => {});
      if (answer === 'fail') {
        return { data: null, error: { status: 500, message: 'Could not read the file.' } };
      }
      const data: SkillFile =
        path === 'SKILL.md'
          ? { path, content: NESTED_SKILL.content, type: 'text' }
          : path === 'long.py'
            ? { path, content: LONG_TEXT, type: 'text' }
            : nestedSkillFile(path);
      return { data, error: null };
    },
    [answer],
  );
  return (
    <FileBrowser
      {...args}
      loadFile={loadFile}
      selected={at.path}
      line={at.line}
      onSelect={(path, line) => setAt({ path, line })}
    />
  );
}

const meta: Meta<typeof Browser> = {
  title: 'Pages/Skills and plugins/File browser',
  component: Browser,
  parameters: { nextjs: { appDirectory: true } },
  args: { files: FILES, label: 'Files of Canvas design', references: NESTED_SKILL.references },
};
export default meta;
type Story = StoryObj<typeof Browser>;

export const Markdown: Story = {};
export const Code: Story = { args: { start: 'scripts/render.py' } };
export const MarkedLine: Story = { args: { start: 'SKILL.md', startLine: 17 } };
export const Picture: Story = { args: { start: 'assets/examples/poster.png' } };
export const Binary: Story = { args: { start: 'canvas-fonts/Lora-Regular.ttf' } };
export const TooLarge: Story = { args: { start: 'references/schema.xsd' } };
export const Loading: Story = { args: { answer: 'wait' } };
export const Failed: Story = { args: { answer: 'fail' } };
export const Empty: Story = { args: { files: [] } };

/** Over 30 files: folders start closed and the tree can be filtered. */
export const ManyFiles: Story = {
  args: {
    files: [
      SKILL_MD,
      ...Array.from({ length: 80 }, (_, i) => ({
        path: `canvas-fonts/a-family-with-a-long-name-${i}-Regular.ttf`,
        size: 90_000 + i,
        type: 'binary' as const,
      })),
      { path: 'long.py', size: 620_000, type: 'text' as const, script: true },
    ],
    references: [],
  },
};

export const LongFile: Story = {
  args: { ...ManyFiles.args, start: 'long.py' },
};

export const Changes: Story = {
  args: {
    start: 'scripts/render.py',
    changes: {
      'scripts/render.py': {
        status: 'changed',
        diff: (
          <FileDiff
            change={{
              path: 'scripts/render.py',
              status: 'changed',
              before: 'print(1)\n',
              after: 'print(2)\n',
            }}
          />
        ),
      },
      'references/guide.md': { status: 'added' },
      'references/old.md': { status: 'removed' },
    },
  },
};
