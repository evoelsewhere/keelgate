import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Button, Stack, Toggle } from '@keelgate/hades';
import { RecordCard, RecordCardList } from './record-card';

describe('RecordCard', () => {
  it('shows the title with its full value as the tooltip, and each field', () => {
    render(<RecordCard title="agent:ten/long-name" fields={[{ label: 'Runs', value: 3 }]} />);
    expect(screen.getByText('agent:ten/long-name')).toHaveAttribute('title', 'agent:ten/long-name');
    expect(screen.getByText('Runs')).toBeInTheDocument();
    expect(screen.getByText('3')).toBeInTheDocument();
  });

  it('is not a control without onClick', () => {
    render(<RecordCard title="static" />);
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('opens on click anywhere, Enter and Space', async () => {
    const onClick = vi.fn();
    // In a panel that takes the focus itself, as that of a tab does.
    render(
      <Stack tabIndex={0}>
        <RecordCard title="row" onClick={onClick} label="View row" />
      </Stack>,
    );
    await userEvent.click(screen.getByRole('button', { name: 'View row' }));
    expect(screen.getByRole('button', { name: 'View row' })).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    await userEvent.keyboard(' ');
    await userEvent.keyboard('a');
    expect(onClick).toHaveBeenCalledTimes(3);
    await userEvent.click(screen.getByText('row'));
    expect(onClick).toHaveBeenCalledTimes(4);
  });

  it('holds its controls beside the button that opens it, and leaves a tap to them', async () => {
    const onClick = vi.fn();
    const onToggle = vi.fn();
    render(
      <RecordCard
        title="row"
        onClick={onClick}
        label="View row"
        trailing={<Toggle checked onChange={onToggle} aria-label="On" />}
        footer={
          <>
            <a href="#run">run-1</a>
            {/* A control that is off, in the wrapper that says why. */}
            <Stack tabIndex={0} aria-label="You may not">
              <Button disabled>Disable</Button>
            </Stack>
          </>
        }
      />,
    );
    const open = screen.getByRole('button', { name: 'View row' });
    expect(open).toBeEmptyDOMElement();
    expect(open.closest('[role]')).toBe(null);
    await userEvent.click(screen.getByRole('switch', { name: 'On' }));
    expect(onToggle).toHaveBeenCalledOnce();
    await userEvent.click(screen.getByRole('link', { name: 'run-1' }));
    await userEvent.click(screen.getByLabelText('You may not'));
    expect(onClick).not.toHaveBeenCalled();
  });

  it('leaves a key pressed on a footer control to that control', () => {
    const onClick = vi.fn();
    render(
      <RecordCard
        title="row"
        onClick={onClick}
        label="View row"
        footer={<Button>Disable</Button>}
      />,
    );
    fireEvent.keyDown(screen.getByRole('button', { name: 'Disable' }), { key: 'Enter' });
    expect(onClick).not.toHaveBeenCalled();
  });

  it('draws a flat row: no capitals in the labels, and a chevron only when it opens', () => {
    const { container, rerender } = render(
      <RecordCard title="row" fields={[{ label: 'Runs', value: 3 }]} />,
    );
    expect(screen.getByText('Runs').className).not.toMatch(/\buppercase\b/);
    expect(container.querySelector('[data-slot="record-card-chevron"]')).toBeNull();
    rerender(<RecordCard title="row" onClick={() => {}} label="View row" />);
    expect(container.querySelector('[data-slot="record-card-chevron"]')).not.toBeNull();
  });

  it('says whether a row that opens in place is open, and then shows its whole title', () => {
    const { rerender } = render(
      <RecordCard title="row" onClick={() => {}} label="Details of row" expanded={false} />,
    );
    const row = screen.getByRole('button', { name: 'Details of row' });
    expect(row).toHaveAttribute('aria-expanded', 'false');
    expect(screen.getByText('row')).toHaveClass('truncate');
    rerender(<RecordCard title="row" onClick={() => {}} label="Details of row" expanded />);
    expect(row).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByText('row')).not.toHaveClass('truncate');
    rerender(<RecordCard title="row" onClick={() => {}} label="Details of row" />);
    expect(row).not.toHaveAttribute('aria-expanded');
  });

  it('shares one card with the other rows of its list, divided by hairlines', () => {
    const { container } = render(
      <RecordCardList>
        <RecordCard title="one" />
        <RecordCard title="two" />
      </RecordCardList>,
    );
    const list = container.querySelector('[data-slot="record-card-list"]') as HTMLElement;
    expect(list.className).toMatch(/\bdivide-y\b/);
    expect(list.children).toHaveLength(2);
    // The rows bring no border of their own.
    for (const row of list.querySelectorAll('[data-slot="record-card"]')) {
      expect(row.className).toContain('border-transparent');
    }
  });
});
