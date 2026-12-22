import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { FrameworkCards } from './framework-cards';

describe('FrameworkCards', () => {
  it('is one radio group, chosen from anywhere on a row', () => {
    const onChange = vi.fn();
    render(<FrameworkCards value="claude-code" onChange={onChange} />);
    expect(screen.getByRole('radiogroup', { name: 'Framework' })).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: 'Claude Code' })).toBeChecked();
    fireEvent.click(screen.getByText('Codex'));
    expect(onChange).toHaveBeenCalledWith('codex');
  });
});
