import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Button } from '@keelgate/hades';
import { RecordCard } from './record-card';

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
});
