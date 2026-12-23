import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { useState } from 'react';
import type { ModelObject, ReasoningEffort } from '@keelgate/shared/api';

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

describe('ModelPicker effort', () => {
  const models = [
    { ...MODELS[0]!, reasoning_efforts: ['low', 'high', 'max'] },
    { ...MODELS[1]!, reasoning_efforts: ['low', 'high'] },
    { id: 'm-3', display_name: 'Three', family: 'anthropic', owned_by: 'bedrock' },
  ] as ModelObject[];

  function Picker({ effort = '' as ReasoningEffort | '', model = 'm-1' }) {
    const [value, setValue] = useState(model);
    const [level, setLevel] = useState<ReasoningEffort | ''>(effort);
    return (
      <ModelPicker
        models={models}
        value={value}
        onChange={setValue}
        effort={{ value: level, onChange: setLevel }}
      />
    );
  }

  const choices = () =>
    within(screen.getByRole('group', { name: 'Effort' }))
      .getAllByRole('button')
      .map((b) => b.textContent);
  const chosen = () =>
    within(screen.getByRole('group', { name: 'Effort' })).getByRole('button', { pressed: true })
      .textContent;
  const choose = (name: string) => fireEvent.click(screen.getByRole('radio', { name }));

  it('offers the default and the levels of the chosen model', () => {
    render(<Picker />);
    expect(choices()).toEqual(['Model default', 'Low', 'High', 'Max']);
    expect(chosen()).toBe('Model default');
  });

  it('keeps a level the next model takes, and says nothing', () => {
    render(<Picker effort="high" />);
    choose('Two');
    expect(chosen()).toBe('High');
    expect(screen.getByRole('status')).toHaveTextContent('');
  });

  it('goes back to the default for a level the next model does not take, and says so', () => {
    render(<Picker effort="max" />);
    choose('Two');
    expect(chosen()).toBe('Model default');
    expect(screen.getByRole('status')).toHaveTextContent('Two does not take Max effort');
    fireEvent.click(screen.getByRole('button', { name: 'Low' }));
    expect(screen.getByRole('status')).toHaveTextContent('');
  });

  it('offers nothing for a model without levels, and says why the level went', () => {
    render(<Picker effort="high" />);
    choose('Three');
    expect(screen.queryByRole('group', { name: 'Effort' })).toBeNull();
    expect(screen.getByRole('status')).toHaveTextContent('Three does not take High effort');
    choose('One');
    expect(chosen()).toBe('Model default');
    expect(screen.getByRole('status')).toHaveTextContent('');
  });

  it('says that a saved level is not one the model takes', () => {
    render(<Picker effort="max" model="m-2" />);
    expect(screen.getByText(/does not take Max effort\. Choose another/)).toBeInTheDocument();
  });

  it('offers no effort to a caller that does not ask for it', () => {
    render(<ModelPicker models={models} value="m-1" onChange={vi.fn()} />);
    expect(screen.queryByText('Effort')).toBeNull();
    expect(screen.queryByRole('status')).toBeNull();
  });
});
