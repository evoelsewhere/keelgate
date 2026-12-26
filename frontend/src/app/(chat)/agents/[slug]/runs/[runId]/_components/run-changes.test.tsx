import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ChangedFile } from '../_lib/run-activity';
import { RunChanges } from './run-changes';

const file = (path: string, lines: number, over: Partial<ChangedFile> = {}): ChangedFile => ({
  path,
  added: lines,
  removed: 0,
  edits: [
    {
      id: path,
      lines: Array.from({ length: lines }, (_, i) => ({ kind: 'add' as const, text: `line ${i}` })),
    },
  ],
  ...over,
});

describe('RunChanges', () => {
  it('shows each file with its diff, folds one, and says what an edit without text is', async () => {
    render(
      <RunChanges
        at={null}
        files={[
          file('internal/a.go', 2),
          file('b.go', 0, { change: 'add', edits: [{ id: 'b', lines: null }] }),
        ]}
      />,
    );
    expect(screen.getByText('2 files')).toBeInTheDocument();
    expect(screen.getByRole('group', { name: 'internal/a.go' })).toHaveTextContent('+ line 1');
    expect(screen.getByRole('group', { name: 'b.go' })).toHaveTextContent(
      'The harness recorded this edit without its text.',
    );
    expect(screen.getByText('new file')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /a\.go/ }));
    expect(screen.queryByText(/line 1/)).toBeNull();
  });

  it('starts a long file cut, with the rest behind a button', async () => {
    render(<RunChanges at={null} files={[file('long.go', 450)]} />);
    expect(screen.queryByText(/line 449/)).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Show all 450 lines' }));
    expect(screen.getByText(/line 449/)).toBeInTheDocument();
  });

  it('folds many files but the one it was opened at, which it brings into view', () => {
    const scrolled = vi.fn();
    Element.prototype.scrollIntoView = scrolled;
    const files = Array.from({ length: 12 }, (_, i) => file(`f${i}.go`, 1));
    render(<RunChanges at="f7.go" files={files} />);
    expect(screen.getAllByRole('button', { expanded: true })).toHaveLength(1);
    expect(screen.getByRole('button', { name: /f7\.go/ })).toHaveAttribute('aria-expanded', 'true');
    expect(scrolled).toHaveBeenCalledOnce();
  });
});
