/** Integration tests for the file browser: the keyboard, reading files, and what each kind shows. */
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { setViewportWidth, VIEWPORT } from '@keelgate/test-utils/viewport';
import type { SkillFile } from '@keelgate/shared/api';
import { NESTED_SKILL, nestedSkillFile } from '../plugin-story-fixtures';
import { FileBrowser, type FileBrowserProps } from './file-browser';
import { LINE_STEP, toSteps } from './code-view';

const SKILL: SkillFile = { path: 'SKILL.md', content: NESTED_SKILL.content, type: 'text' };
const FILES = [{ path: 'SKILL.md', size: SKILL.content.length }, ...NESTED_SKILL.files];

// The error alert offers a page refresh when it is given no retry of its own.
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn() }) }));

vi.setConfig({ testTimeout: 15_000 });

function Harness({ loadFile }: { loadFile: FileBrowserProps['loadFile'] }) {
  const [selected, setSelected] = useState<{ path?: string; line?: number }>({});
  return (
    <FileBrowser
      files={FILES}
      label="Files of the skill"
      initial={{ 'SKILL.md': SKILL }}
      loadFile={loadFile}
      selected={selected.path}
      line={selected.line}
      references={NESTED_SKILL.references}
      onSelect={(path, line) => setSelected({ path, line })}
    />
  );
}

const answer = () => vi.fn(async (path: string) => ({ data: nestedSkillFile(path), error: null }));

const item = (name: RegExp) => screen.getByRole('treeitem', { name });

beforeEach(() => setViewportWidth(VIEWPORT.desktop));
afterEach(() => vi.restoreAllMocks());

describe('FileBrowser', () => {
  it('opens SKILL.md drawn, and a relative link opens the other file', async () => {
    const load = answer();
    renderWithProviders(<Harness loadFile={load} />);

    expect(screen.getByRole('heading', { name: 'Canvas design' })).toBeVisible();
    await userEvent.click(screen.getByRole('link', { name: 'the guide' }));

    expect(await screen.findByRole('heading', { name: 'Layout' })).toBeVisible();
    expect(load).toHaveBeenCalledTimes(1);
  });

  it('moves, opens, closes and selects from the keyboard', async () => {
    renderWithProviders(<Harness loadFile={answer()} />);
    const user = userEvent.setup();
    const first = item(/^SKILL\.md/);
    first.focus();

    await user.keyboard('{ArrowDown}');
    expect(item(/^assets/)).toHaveFocus();
    await user.keyboard('{ArrowLeft}');
    expect(item(/^assets/)).toHaveAttribute('aria-expanded', 'false');
    await user.keyboard('{ArrowRight}{ArrowRight}');
    expect(item(/^examples/)).toHaveFocus();
    await user.keyboard('{ArrowLeft}{ArrowLeft}');
    expect(item(/^assets/)).toHaveFocus();
    await user.keyboard('{End}');
    expect(item(/^render\.py/)).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(item(/^render\.py/)).toHaveAttribute('aria-selected', 'true');
    await user.keyboard('{Home}');
    expect(first).toHaveFocus();
    expect(screen.getAllByRole('treeitem').filter((el) => el.tabIndex === 0)).toHaveLength(1);
  });

  it('shows a broken reference of the open file and leads to its line', async () => {
    renderWithProviders(<Harness loadFile={answer()} />);

    await userEvent.click(screen.getByRole('button', { name: 'Show line 17' }));

    expect(document.querySelector('[data-slot="marked-line"]')).toHaveTextContent(
      'references/checklist.md',
    );
  });

  it('says what a binary file is, and retries a failed read', async () => {
    let fail = true;
    const load = vi.fn(async (path: string) =>
      fail
        ? { data: null, error: { status: 500, message: 'Could not read the file.' } }
        : { data: nestedSkillFile(path), error: null },
    );
    renderWithProviders(<Harness loadFile={load} />);

    await userEvent.click(item(/Lora-Regular/));
    expect(await screen.findByText('Could not read the file.')).toBeVisible();
    fail = false;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));

    expect(await screen.findByText(/^Binary file/)).toBeVisible();
  });
});

describe('FileBrowser on a phone', () => {
  it('lists the files, opens one over the list and comes back', async () => {
    setViewportWidth(VIEWPORT.phone);
    renderWithProviders(<Harness loadFile={answer()} />);
    expect(screen.queryByRole('button', { name: 'All files' })).toBeNull();

    await userEvent.click(item(/^SKILL\.md/));
    expect(screen.queryByRole('tree')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'All files' }));

    expect(screen.getByRole('tree')).toBeVisible();
  });
});

describe('toSteps', () => {
  it('draws a long file in steps and cuts a line without end', () => {
    const many = toSteps(Array.from({ length: LINE_STEP * 2 + 1 }, () => [{ text: 'x' }]));
    expect(many.map((s) => [s.start, s.lines.length])).toEqual([
      [1, LINE_STEP],
      [LINE_STEP + 1, LINE_STEP],
      [LINE_STEP * 2 + 1, 1],
    ]);
    const [one] = toSteps([[{ text: 'x'.repeat(1_000_000) }]]);
    expect(one!.lines[0]![0]!.text).toHaveLength(100_000);
  });
});
