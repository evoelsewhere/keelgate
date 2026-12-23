import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import type { ModelObject } from '@keelgate/shared/api';

import { ModelPicker } from './model-picker';

const MODELS = [
  { id: 'm-1', display_name: 'One', family: 'anthropic', owned_by: 'bedrock' },
  { id: 'm-2', display_name: 'Two', family: 'anthropic', owned_by: 'bedrock' },
] as ModelObject[];

describe('ModelPicker filter', () => {
  const many = (n: number) =>
    Array.from({ length: n }, (_, i) => ({
      id: `m-${i}`,
      display_name: `Model ${i}`,
      family: 'anthropic',
      owned_by: 'bedrock',
    })) as ModelObject[];

  it('shows the filter only when there are more than 8 models', () => {
    const { rerender } = render(<ModelPicker models={many(8)} value="m-0" onChange={vi.fn()} />);
    expect(screen.queryByLabelText('Filter models')).toBeNull();
    rerender(<ModelPicker models={many(9)} value="m-0" onChange={vi.fn()} />);
    expect(screen.getByLabelText('Filter models')).toBeInTheDocument();
  });
});

describe('ModelPicker rows', () => {
  it('names the vendor in sentence case and chooses a model from its row', () => {
    const onChange = vi.fn();
    render(<ModelPicker models={MODELS} value="m-1" onChange={onChange} />);
    expect(screen.getByText('Anthropic')).toBeInTheDocument();
    fireEvent.click(screen.getByText('m-2'));
    expect(onChange).toHaveBeenCalledWith('m-2');
    expect(screen.getAllByText('bedrock')).toHaveLength(2);
  });

  it('writes the price in words under the name, with no dot to read', () => {
    const priced = {
      ...MODELS[0]!,
      pricing: { effective_input_cost_per_1m: 3, effective_output_cost_per_1m: 15 },
    } as ModelObject;
    render(<ModelPicker models={[priced]} value="m-1" onChange={vi.fn()} />);
    expect(screen.getByText('$3 / $15 per 1M tokens')).toBeInTheDocument();
    expect(screen.queryByText(/·/)).toBeNull();
  });

  it('says that a model is not reachable', () => {
    render(
      <ModelPicker
        models={[{ ...MODELS[0]!, status: 'unavailable' }]}
        value="m-1"
        onChange={vi.fn()}
      />,
    );
    expect(screen.getByText('Not reachable')).toBeInTheDocument();
  });
});
