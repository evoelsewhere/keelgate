import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Button } from '@keelgate/hades';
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

  it('opens on click, Enter and Space', () => {
    const onClick = vi.fn();
    render(<RecordCard title="row" onClick={onClick} label="View row" />);
    const card = screen.getByRole('button', { name: 'View row' });
    fireEvent.click(card);
    fireEvent.keyDown(card, { key: 'Enter' });
    fireEvent.keyDown(card, { key: ' ' });
    fireEvent.keyDown(card, { key: 'a' });
    expect(onClick).toHaveBeenCalledTimes(3);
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
