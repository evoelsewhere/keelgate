import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, fireEvent } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';

const agent = {
  name: 'Reviewer',
  slug: 'reviewer',
  identityMode: 'autonomous',
  updatedAt: '2026-10-25T00:00:00Z',
  canEdit: true,
  declared: false,
};
let current = agent;
let savedEffort = '';
let framework = 'claude-code';
let dirty = true;
let changed: string[] = ['the instructions', 'the run budget'];
let removed = false;
let saving = false;
let saveError: string | null = null;
let saveErrorSection: string | null = null;
let connectionsError: string | null = null;
let untried: string | null = null;
let untriedReason = '';
const handleSave = vi.fn(async () => true);
const setRunModelChoice = vi.fn();
const setBudget = vi.fn();
const storedMcpTools = ['mcp:github:issues.list:use', 'mcp:github:pulls.get:use', 'mcp:slack:use'];

let proposes: ((change: object) => void) | undefined;

vi.mock('../_hooks/use-agent-configuration', () => ({
  useAgentConfiguration: (propose?: (change: object) => void) => ({
    ...((proposes = propose), {}),
    agent: current,
    name: current.name,
    setName: vi.fn(),
    description: '',
    models: [],
    systemPrompt: 'Review every pull request.\nBe brief.',
    framework,
    setFramework: vi.fn(),
    modelId: 'anthropic/claude-sonnet-4-6',
    reasoningEffort: savedEffort,
    savedReasoningEffort: savedEffort,
    setReasoningEffort: vi.fn(),
    runModelChoice: 'allowed',
    setRunModelChoice,
    mcpTools: storedMcpTools,
    mcpServers: [],
    mcpCatalog: [],
    mcpLoaded: false,
    availableConnections: connectionsError ? null : [],
    connectionsError,
    connectors: [{ connection: 'jira', actions: ['read'] }],
    setDescription: vi.fn(),
    budgets: agentBudgetValues(null),
    setBudget,
    maxConcurrentRuns: '10',
    idleTimeoutOn: false,
    idleTimeoutInput: '1200',
    loopGuardrails: {},
    isDirty: dirty,
    changes: dirty ? changed : [],
    removesAccess: removed,
    saveError,
    saveErrorSection,
    untried,
    untriedReason,
    setUntriedReason: vi.fn(),
    saving,
    handleSave,
    handleDiscard: vi.fn(),
    deleteOpen: false,
    setDeleteOpen: vi.fn(),
    handleDelete: vi.fn(),
  }),
}));

import { AgentConfigureModal } from './agent-configure-modal';
import { DESK, PROPOSALS } from '../../../factories/_components/factories-mock-data';
import { agentBudgetValues } from '../../_lib/budgets';

function renderModal(
  props: { initialSection?: string; onClose?: () => void } = {},
  options?: Parameters<typeof renderWithProviders>[1],
) {
  return renderWithProviders(
    <AgentConfigureModal
      open
      onClose={props.onClose ?? vi.fn()}
      initialSection={props.initialSection}
    />,
    options,
  );
}

describe('AgentConfigureModal', () => {
  beforeEach(() => {
    dirty = true;
    saving = false;
    saveError = null;
    saveErrorSection = null;
    untried = null;
    untriedReason = '';
    changed = ['the instructions', 'the run budget'];
    removed = false;
    current = agent;
    savedEffort = '';
    framework = 'claude-code';
    handleSave.mockClear();
  });

  it('renders nothing while closed', () => {
    renderWithProviders(<AgentConfigureModal open={false} onClose={vi.fn()} />);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  const close = () => fireEvent.click(screen.getByRole('button', { name: 'Close' }));

  it('asks to save, discard or keep editing before it closes with changes', () => {
    const onClose = vi.fn();
    renderModal({ onClose });
    close();
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByText('Save your changes?')).toBeInTheDocument();
    expect(
      screen.getByText('You changed the instructions and the run budget.'),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Keep editing' }));
    expect(screen.queryByText('Save your changes?')).toBeNull();
    expect(onClose).not.toHaveBeenCalled();

    close();
    fireEvent.click(screen.getAllByRole('button', { name: 'Discard' }).at(-1)!);
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(handleSave).not.toHaveBeenCalled();
  });

  it('saves from that question and closes once the save lands', async () => {
    const onClose = vi.fn();
    renderModal({ onClose });
    close();
    fireEvent.click(screen.getAllByRole('button', { name: 'Save changes' }).at(-1)!);
    expect(handleSave).toHaveBeenCalledTimes(1);
    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });

  it('stays open when that save is refused', async () => {
    handleSave.mockResolvedValueOnce(false);
    const onClose = vi.fn();
    renderModal({ onClose });
    close();
    fireEvent.click(screen.getAllByRole('button', { name: 'Save changes' }).at(-1)!);
    await vi.waitFor(() => expect(screen.queryByText('Save your changes?')).toBeNull());
    expect(onClose).not.toHaveBeenCalled();
  });

  it('asks for a reason when the gate holds the version back, and leads to the evals', () => {
    untried = 'worse';
    const { unmount } = renderModal();
    expect(screen.getByText(/found this version worse/)).toBeInTheDocument();
    expect(screen.getByLabelText('Reason to save it all the same')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Save all the same' })).toBeDisabled();
    const link = screen.getByRole('link', { name: 'compare it under Evals' });
    expect(link).toHaveAttribute('href', `/agents/${agent.slug}?tab=evals`);
    expect(link).toHaveAttribute('target', '_blank');
    unmount();
    untriedReason = 'Urgent';
    renderModal();
    expect(screen.getByRole('button', { name: 'Save all the same' })).toBeEnabled();
  });

  it('closes without asking when nothing changed', () => {
    dirty = false;
    const onClose = vi.fn();
    renderModal({ onClose });
    close();
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(screen.queryByText('Save your changes?')).toBeNull();
  });

  it('shows the footer only once something changed', () => {
    dirty = false;
    const { unmount } = renderModal();
    expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Discard' })).toBeNull();
    unmount();
    dirty = true;
    renderModal();
    expect(screen.getByText('2 unsaved changes')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeEnabled();
  });

  const rolls =
    'New runs use the new model and framework. Runs in progress keep the old ones; very long ones can be stopped.';
  const ends = 'Access you removed ends at once, also for runs in progress.';

  it('says nothing about open runs for an edit that does not touch them', () => {
    renderModal();
    expect(screen.queryByText(rolls)).toBeNull();
    expect(screen.queryByText(ends)).toBeNull();
  });

  it('says that runs in progress keep the old model or framework', () => {
    changed = ['the framework'];
    renderModal();
    expect(screen.getByText('1 unsaved change')).toBeInTheDocument();
    expect(screen.getByText(rolls)).toBeInTheDocument();
    expect(screen.queryByText(ends)).toBeNull();
  });

  it('adds that removed access ends at once, and says only that when nothing else rolls', () => {
    changed = ['the model', 'the tools'];
    removed = true;
    const { unmount } = renderModal();
    expect(screen.getByText(rolls)).toBeInTheDocument();
    expect(screen.getByText(ends)).toBeInTheDocument();
    unmount();
    changed = ['the tools'];
    renderModal();
    expect(screen.getByText(ends)).toBeInTheDocument();
    expect(screen.queryByText(rolls)).toBeNull();
  });

  it('lets the owner keep every run on the agent’s model', () => {
    renderModal({ initialSection: 'behaviour' });
    fireEvent.click(screen.getByRole('button', { name: 'Always this model' }));
    expect(setRunModelChoice).toHaveBeenCalledWith('fixed');
  });

  it('names the agent in the title', () => {
    renderModal();
    expect(screen.getByRole('heading', { name: 'Configure Reviewer' })).toBeInTheDocument();
  });

  it('marks the section a refused value is in, and leads there', () => {
    saveError = 'Pause after must be greater than warn after.';
    saveErrorSection = 'guardrails';
    renderModal();
    expect(screen.getByRole('alert')).toHaveTextContent('Pause after must be greater');
    expect(screen.getByRole('button', { name: /Guardrails.*Has an error/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Go to Guardrails' }));
    expect(screen.getByRole('button', { name: /Guardrails/, current: true })).toBeInTheDocument();
  });

  it('lets an editor change an agent built in the dashboard', () => {
    current = agent;
    renderWithProviders(<AgentConfigureModal open onClose={vi.fn()} />);
    expect(screen.getByDisplayValue('Reviewer')).toBeEnabled();
  });

  it('states every value as text for a declared agent, with nothing to save', () => {
    current = { ...agent, declared: true };
    renderWithProviders(<AgentConfigureModal open onClose={vi.fn()} />);
    expect(screen.getByText('Reviewer')).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).toBeNull();
    // The banner and header pill say so once; there is nothing to save.
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
    expect(screen.getByText(/This is a read-only config view/)).toBeInTheDocument();
    expect(screen.getByText('Read-only')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Discard' })).toBeNull();
  });

  it('shows a stored framework it does not know by its id, and offers the ones it does', () => {
    framework = 'bogus';
    const { unmount } = renderModal({ initialSection: 'behaviour' });
    expect(screen.getByRole('radio', { name: 'Evo Harness' })).not.toBeChecked();
    expect(screen.getByRole('radio', { name: 'Codex' })).not.toBeChecked();
    unmount();
    current = { ...agent, declared: true };
    renderModal({ initialSection: 'behaviour' });
    expect(screen.getByText('bogus')).toBeInTheDocument();
  });

  it('takes changes of an agent of a repository, and proposes them', async () => {
    current = { ...agent, declared: true, canEdit: false };
    handleSave.mockImplementationOnce(async () => {
      proposes?.({ name: 'Reviewer 2' });
      return false;
    });
    const onClose = vi.fn();
    renderWithProviders(
      <AgentConfigureModal
        open
        onClose={onClose}
        proposeIn={{ factory: DESK, open: PROPOSALS.slice(0, 1), refresh: vi.fn() }}
      />,
    );
    expect(screen.getByDisplayValue('Reviewer')).toBeEnabled();
    expect(screen.queryByText('Managed in git')).toBeNull();
    expect(screen.getByRole('link', { name: /#58 Let the Builder/ })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Delete agent' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Propose change' }));
    expect(await screen.findByRole('textbox', { name: 'Title of the pull request' })).toHaveValue(
      'Change Reviewer',
    );
    expect(onClose).not.toHaveBeenCalled();
  });

  it('has no Danger zone for an agent managed in git', () => {
    current = { ...agent, declared: true };
    renderModal();
    expect(screen.queryByRole('button', { name: 'Delete agent' })).toBeNull();
  });

  it('offers a Danger zone to an editor', () => {
    current = { ...agent, canDelete: true } as typeof agent;
    renderModal();
    fireEvent.click(screen.getByRole('button', { name: 'Delete agent' }));
    // The section in the list, and now the button that deletes.
    expect(screen.getAllByRole('button', { name: 'Delete agent' })).toHaveLength(2);
  });

  it('states the slug and whom the agent acts as as facts', () => {
    renderModal();
    expect(screen.getAllByRole('term').map((term) => term.textContent)).toEqual([
      'Slug',
      'Acts as',
    ]);
    expect(screen.getByRole('button', { name: 'Copy Slug' })).toBeInTheDocument();
    expect(
      screen.getByText('Itself, with its own access. Set when the agent was created.'),
    ).toBeInTheDocument();
    expect(screen.queryByText('Read-only')).toBeNull();
  });

  it('shows only the limits the platform enforces', () => {
    renderModal({ initialSection: 'guardrails' });
    expect(screen.getByRole('switch', { name: 'Agent budget' })).toBeInTheDocument();
    expect(screen.queryByText('Planned')).toBeNull();
    expect(screen.queryByText('Coming soon')).toBeNull();
  });

  it('leaves the switch of a budget alone when its amount is cleared', () => {
    renderModal({ initialSection: 'guardrails' });
    fireEvent.change(screen.getByLabelText('Agent budget in USD'), { target: { value: '' } });
    expect(setBudget.mock.calls).toEqual([['agentBudgetUsd', '']]);
  });

  it('states every value as text in a locked tenant', () => {
    current = agent;
    renderWithProviders(<AgentConfigureModal open onClose={vi.fn()} />, { apiAuthoring: false });
    expect(screen.getByText('Reviewer')).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).toBeNull();
  });

  it('states the behaviour as text to a viewer who cannot edit', () => {
    current = { ...agent, canEdit: false };
    renderModal({ initialSection: 'behaviour' });
    expect(screen.getByText(/Review every pull request\./)).toBeInTheDocument();
    expect(screen.getByText('Claude Code')).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.queryByRole('radio')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull();
  });

  it('states the tools and connections as text to a viewer who cannot edit', () => {
    current = { ...agent, canEdit: false };
    renderModal({ initialSection: 'tools' });
    expect(screen.getByText('jira: read')).toBeInTheDocument();
    expect(screen.queryByRole('checkbox')).toBeNull();
  });

  it('does not close while a save is in flight', () => {
    saving = true;
    const onClose = vi.fn();
    renderModal({ onClose });
    fireEvent.click(screen.getAllByRole('button', { name: 'Close' }).at(-1)!);
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.queryByText('Discard unsaved changes?')).toBeNull();
  });

  it("shows the stored model when it is not in the viewer's catalogue", () => {
    current = { ...agent, canEdit: false };
    renderModal({ initialSection: 'behaviour' });
    expect(screen.getAllByText('anthropic/claude-sonnet-4-6').length).toBeGreaterThan(0);
  });

  it('keeps the saved effort on offer for a model the catalogue does not hold', () => {
    savedEffort = 'high';
    renderModal({ initialSection: 'behaviour' });
    expect(screen.getByRole('button', { name: 'High', pressed: true })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Model default' })).toBeInTheDocument();
  });

  it('states the effort to a viewer who cannot edit', () => {
    current = { ...agent, canEdit: false };
    savedEffort = 'xhigh';
    renderModal({ initialSection: 'behaviour' });
    expect(screen.getByText('Extra high')).toBeInTheDocument();
  });

  it('says that new runs use a changed effort, which replaces no instance', () => {
    changed = ['the effort'];
    renderModal();
    expect(screen.getByText('New runs use the new effort.')).toBeInTheDocument();
    expect(screen.queryByText(/Runs in progress keep the old/)).toBeNull();
  });

  it('shows server-wide and uncatalogued grants to a read-only viewer', () => {
    current = { ...agent, canEdit: false };
    renderModal({ initialSection: 'tools' });
    for (const scope of storedMcpTools) expect(screen.getByText(scope)).toBeInTheDocument();
  });
});

describe('connections that did not load', () => {
  afterEach(() => {
    connectionsError = null;
  });

  it('says so, and not that there are none', () => {
    current = agent;
    connectionsError = 'Connections are unavailable right now.';
    renderModal({ initialSection: 'tools' });
    expect(
      screen.getByText('Connections failed to load: Connections are unavailable right now.'),
    ).toBeInTheDocument();
    expect(screen.queryByText(/No connections are registered/)).toBeNull();
  });
});
