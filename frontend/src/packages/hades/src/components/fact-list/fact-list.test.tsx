import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { FactList } from './fact-list';

const FACTS = [
  { label: 'Model', value: 'claude-sonnet-4-6' },
  { label: 'Agent ID', value: 'agt_1', mono: true, copy: 'agt_1' },
];

describe('FactList', () => {
  it('is a description list that pairs each label with its value', () => {
    const { container } = render(<FactList facts={FACTS} />);
    expect(container.querySelector('dl')).not.toBeNull();
    expect([...container.querySelectorAll('dt')].map((d) => d.textContent)).toEqual([
      'Model',
      'Agent ID',
    ]);
    expect(container.querySelectorAll('dd')[1]).toHaveTextContent('agt_1');
  });

  it('copies only the values that ask for it', () => {
    render(<FactList facts={FACTS} />);
    expect(screen.getByRole('button', { name: 'Copy Agent ID' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Copy Model' })).toBeNull();
  });

  it('sets a value in mono when asked, and stacks under the label on request', () => {
    const { container, rerender } = render(<FactList facts={FACTS} />);
    expect(screen.getByText('agt_1').className).toContain('font-mono');
    const row = () => container.querySelector('dl > div') as HTMLElement;
    expect(row().className).toContain('grid');
    rerender(<FactList facts={FACTS} stacked />);
    expect(row().className).toContain('flex-col');
  });
});
