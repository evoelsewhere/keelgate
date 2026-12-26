import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import type { AgentBuilderStateShape } from '../../_hooks/use-agent-builder';
import { StepBehaviour } from './step-behaviour';

const reloadModels = vi.fn();
const setField = vi.fn();
const builder = {
  fields: {
    systemPrompt: '',
    framework: 'claude-code',
    modelId: '',
    runModelChoice: 'allowed',
  },
  setField: (...args: unknown[]) => setField(...args),
  catalogues: {
    models: [],
    status: { models: 'error' },
    errors: { models: 'The inference gateway did not answer.' },
  },
  reloadModels,
} as unknown as AgentBuilderStateShape;

vi.mock('../../_context/agent-builder-context', () => ({
  useAgentBuilderContext: () => builder,
}));

describe('StepBehaviour', () => {
  it('lets the owner keep every run on the agent’s model', () => {
    render(<StepBehaviour />);
    fireEvent.click(screen.getByRole('button', { name: 'Always this model' }));
    expect(setField).toHaveBeenCalledWith('runModelChoice', 'fixed');
  });
});

describe('StepBehaviour when the models did not load', () => {
  it('claims no count and offers to read them again', () => {
    render(<StepBehaviour />);
    expect(screen.queryByText(/enabled for this framework/)).toBeNull();
    expect(screen.getByRole('alert')).toHaveTextContent('The inference gateway did not answer.');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(reloadModels).toHaveBeenCalled();
  });
});

describe('StepBehaviour with models of several providers', () => {
  const models = [
    {
      id: 'anthropic/sonnet',
      display_name: 'Sonnet',
      family: 'anthropic',
      harnesses: ['claude-code'],
    },
    { id: 'openai/gpt', display_name: 'GPT', family: 'openai', harnesses: ['codex'] },
  ];
  const before = { fields: builder.fields, catalogues: builder.catalogues };
  const show = (framework: string, modelId: string) => {
    setField.mockClear();
    Object.assign(builder, {
      fields: { ...before.fields, framework, modelId },
      catalogues: { models, status: { models: 'success' }, errors: {} },
    });
    return render(<StepBehaviour />);
  };
  afterEach(() => void Object.assign(builder, before));

  it('lists those of the framework, and says where to add one when there is none', () => {
    const { unmount } = show('codex', '');
    expect(screen.getByRole('radio', { name: 'GPT' })).toBeInTheDocument();
    expect(screen.queryByRole('radio', { name: 'Sonnet' })).toBeNull();
    expect(screen.getByText('1 enabled for this framework')).toBeInTheDocument();
    unmount();
    show('evo', '');
    expect(screen.getByText(/No model is enabled for Evo Harness/)).toBeInTheDocument();
  });

  it('takes the model away when the new framework does not run on it', () => {
    show('claude-code', 'anthropic/sonnet');
    fireEvent.click(screen.getByRole('radio', { name: 'Codex' }));
    expect(setField.mock.calls).toEqual([
      ['framework', 'codex'],
      ['modelId', ''],
    ]);
  });
});
