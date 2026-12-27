import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';

import { BUNDLE_FIXTURES } from '../../../catalogs/_components/bundle-story-fixtures';
import type { AgentBuilderStateShape } from '../../_hooks/use-agent-builder';
import { StepReview } from './step-review';

const builder = {
  fields: {
    name: 'Coder',
    slug: 'coder',
    identityMode: 'autonomous',
    framework: 'claude-code',
    modelId: '',
    systemPrompt: '',
    bundles: ['code-review-kit', 'design-studio'],
    mcpTools: [],
    connectors: [],
    connectivityMode: 'none',
    connectivityHosts: '',
    environments: [
      { environment_id: 'env-go', is_default: true },
      { environment_id: 'env-gone', is_default: false },
    ],
    agentBudgetOn: false,
    runBudgetOn: false,
    capacityOn: false,
    repeatedCallOn: false,
    waitRearmOn: false,
  },
  catalogues: {
    models: [],
    environments: [{ id: 'env-go', name: 'Go services' }],
    bundles: BUNDLE_FIXTURES,
    factories: [],
    status: { environments: 'success', bundles: 'success' },
  },
  goTo: vi.fn(),
  createBlockers: [],
  submitError: null,
} as unknown as AgentBuilderStateShape;

vi.mock('../../_context/agent-builder-context', () => ({
  useAgentBuilderContext: () => builder,
}));

describe('StepReview', () => {
  it('names an attached environment that no longer exists instead of showing its id', () => {
    render(<StepReview />);
    expect(
      screen.getByText('Go services, Deleted environment (default: Go services)'),
    ).toBeInTheDocument();
    expect(screen.queryByText(/env-gone/)).toBeNull();
  });

  it('does not report attached environments as deleted while the catalogue loads', () => {
    builder.catalogues.status.environments = 'loading';
    render(<StepReview />);
    expect(screen.getByText('Loading environments.')).toBeInTheDocument();
    expect(screen.queryByText(/Deleted environment/)).toBeNull();
    builder.catalogues.status.environments = 'success';
  });

  it('has a group per step, each with a way back to it', () => {
    render(<StepReview />);
    const names = [
      'Who it is',
      'How it behaves',
      'Skills and plugins',
      'What it can use',
      'Limits',
    ];
    for (const name of names) expect(screen.getByText(name)).toBeInTheDocument();
    expect(screen.getByText('Itself, with its own access')).toBeInTheDocument();
    expect(screen.getByText('None. It cannot call any tool.')).toBeInTheDocument();
    expect(screen.getByText('No direct network access')).toBeInTheDocument();
    const edits = screen.getAllByRole('button', { name: 'Edit' });
    expect(edits).toHaveLength(5);
    for (const button of edits) fireEvent.click(button);
    // Identity, Behaviour, Skills, Tools & access, Guardrails: the order of the steps.
    expect(vi.mocked(builder.goTo).mock.calls.map(([step]) => step)).toEqual([0, 1, 2, 3, 4]);
  });

  it('words the model, the budgets and what is left to the platform', () => {
    builder.catalogues.models = [
      { id: 'm1', display_name: 'Claude Sonnet', owned_by: 'bedrock' },
    ] as never;
    Object.assign(builder.fields, {
      modelId: 'm1',
      agentBudgetOn: true,
      agentBudgetUsd: '150',
      agentBudgetCadence: 'monthly',
    });
    render(<StepReview />);
    expect(screen.getByText('Claude Sonnet on bedrock')).toBeInTheDocument();
    expect(screen.getByText('$150 per month')).toBeInTheDocument();
    expect(screen.getByText('No cap')).toBeInTheDocument();
    // Capacity, the idle timeout and the two loop limits.
    expect(screen.getAllByText('Platform default')).toHaveLength(4);
    builder.catalogues.models = [];
    Object.assign(builder.fields, { modelId: '', agentBudgetOn: false });
  });

  it('states no cap for a budget it would refuse', () => {
    Object.assign(builder.fields, { agentBudgetOn: true, agentBudgetUsd: '1,000' });
    render(<StepReview />);
    expect(screen.getByText('Not a valid amount')).toBeInTheDocument();
    expect(screen.queryByText('$1,000 per month')).toBeNull();
    Object.assign(builder.fields, { agentBudgetOn: false });
  });

  it('lists the granted scopes', () => {
    builder.fields.mcpTools = ['mcp:github:issues.list:use', 'mcp:github:pulls.get:use'];
    render(<StepReview />);
    expect(screen.getByText('2 tools on 1 server')).toBeInTheDocument();
    // Directly under the row that counts them, before the connections.
    const scope = screen.getByText('mcp:github:issues.list:use');
    const connections = screen.getByText('Connections');
    expect(
      scope.compareDocumentPosition(connections) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    builder.fields.mcpTools = [];
  });

  it('shows the first lines of long instructions, and the rest on request', () => {
    builder.fields.systemPrompt = Array.from({ length: 9 }, (_, i) => `Rule ${i + 1}.`).join('\n');
    render(<StepReview />);
    const toggle = screen.getByRole('button', { name: 'Show all' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(toggle);
    expect(screen.getByRole('button', { name: 'Show less' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    builder.fields.systemPrompt = '';
  });

  it('names the chosen bundles with their distinct skill count', () => {
    render(<StepReview />);
    expect(screen.getByText('Code review kit, Design studio (8 skills)')).toBeInTheDocument();
  });
});
