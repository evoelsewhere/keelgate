import { describe, expect, it, vi } from 'vitest';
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
    expect(screen.queryByText(/enabled by your platform/)).toBeNull();
    expect(screen.getByRole('alert')).toHaveTextContent('The inference gateway did not answer.');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(reloadModels).toHaveBeenCalled();
  });
});
