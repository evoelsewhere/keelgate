import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Checkbox, RadioGroup, RadioGroupItem } from '@keelgate/hades';
import { OptionRow } from './option-row';

describe('OptionRow', () => {
  it('chooses a radio from anywhere on its row, and with the arrow keys', async () => {
    const onChange = vi.fn();
    render(
      <RadioGroup value="one" onValueChange={onChange} aria-label="Choice">
        {['one', 'two'].map((id) => (
          <OptionRow
            key={id}
            title={id}
            detail={`detail of ${id}`}
            selected={id === 'one'}
            onSelect={() => onChange(id)}
            control={<RadioGroupItem value={id} aria-label={id} />}
          />
        ))}
      </RadioGroup>,
    );
    await userEvent.click(screen.getByText('detail of two'));
    expect(onChange).toHaveBeenLastCalledWith('two');
    onChange.mockClear();
    screen.getByRole('radio', { name: 'one' }).focus();
    await userEvent.keyboard('{ArrowDown}');
    expect(screen.getByRole('radio', { name: 'two' })).toHaveFocus();
  });

  it('toggles a checkbox once, whether the box or the row is pressed', async () => {
    const onSelect = vi.fn();
    render(
      <OptionRow
        title="Slack"
        selected={false}
        onSelect={onSelect}
        control={<Checkbox checked={false} onChange={onSelect} aria-label="Grant Slack" />}
      />,
    );
    await userEvent.click(screen.getByRole('checkbox', { name: 'Grant Slack' }));
    expect(onSelect).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByText('Slack'));
    expect(onSelect).toHaveBeenCalledTimes(2);
  });

  it('says in words that an option is not reachable, and marks the chosen one', () => {
    render(<OptionRow title="Jira" selected unavailable="Not reachable" control={null} />);
    expect(screen.getByText('Not reachable')).toBeInTheDocument();
    expect(screen.getByText('Jira').closest('[data-slot="option-row"]')).toHaveAttribute(
      'data-selected',
      'true',
    );
  });

  it('ignores its row while disabled', async () => {
    const onSelect = vi.fn();
    render(<OptionRow title="Jira" selected={false} disabled onSelect={onSelect} control={null} />);
    await userEvent.click(screen.getByText('Jira'));
    expect(onSelect).not.toHaveBeenCalled();
  });
});
