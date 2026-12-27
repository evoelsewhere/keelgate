import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactElement } from 'react';
import { render as renderBare, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { setViewportWidth, VIEWPORT } from '@keelgate/test-utils/viewport';
import type { ModelObject, RunWithAttribution } from '@keelgate/shared/api';
import type { AgentTypeRow } from '@keelgate/app/(dashboard)/agents/_types';
import { PreferencesProvider } from '@keelgate/app/(dashboard)/_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '@keelgate/app/(dashboard)/_preferences/preferences.schema';
import { carryDraft, handedOver } from '../_lib/hand-over';
import { ChatPage } from './chat-page';

const api = vi.hoisted(() => ({
  agents: [] as AgentTypeRow[],
  agentsThrow: false,
  runs: [] as RunWithAttribution[],
  runsError: null as string | null,
  agentsError: null as string | null,
  /** Holds the agent list back until the test lets it go. */
  hold: null as Promise<void> | null,
  scopes: [] as string[],
  locked: false,
  start: vi.fn(),
  models: [] as ModelObject[],
}));

vi.mock('@keelgate/app/(dashboard)/agents/_services/agents-api', () => ({
  fetchAgentTypes: async () => {
    if (api.hold) await api.hold;
    if (api.agentsThrow) throw new Error('unreadable body');
    return api.agentsError
      ? { data: [], error: api.agentsError }
      : { data: api.agents, error: null };
  },
  fetchStartRun: (...args: unknown[]) => api.start(...args),
  fetchModels: async () => ({ data: api.models, error: null }),
}));
vi.mock('../_hooks/use-own-runs', () => ({
  useOwnRuns: () => ({ runs: api.runs, error: api.runsError, loaded: true }),
}));
vi.mock('@keelgate/app/(dashboard)/_components/permissions-provider', () => ({
  useSession: () => ({ user: { name: 'Sam Lee' }, scopes: api.scopes, loaded: true }),
  useHasScope: (scope: string) => api.scopes.includes(scope),
  useTenantLocked: () => api.locked,
}));
const replace = vi.hoisted(() => vi.fn());
vi.mock('next/navigation', () => ({ useRouter: () => ({ replace }) }));

/** The page inside the layout's preferences, which hold the width of its pane. */
const render = (page: ReactElement) =>
  renderBare(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>{page}</PreferencesProvider>,
  );

const agent = (slug: string, name: string, canRun = true) =>
  ({
    id: `at-${slug}`,
    slug,
    name,
    description: `${name} does things.`,
    identityMode: 'autonomous',
    state: 'active',
    canRun,
  }) as AgentTypeRow;

const CODER = agent('coder', 'Coder');
const REVIEWER = agent('reviewer', 'Reviewer');
const LOCKED = agent('locked', 'Locked', false);

const composer = () => screen.findByRole('textbox', { name: 'Describe the task' });
/** The composer once the agent it starts is known, which the picker's button names. */
const composerFor = async (name: string) => {
  await screen.findByRole('button', { name: `Agent: ${name}` });
  return composer();
};

beforeEach(() => {
  api.agents = [CODER, REVIEWER, LOCKED];
  api.runs = [];
  api.start.mockReset();
  api.models = [];
  api.agentsThrow = false;
  api.agentsError = null;
  api.runsError = null;
  api.hold = null;
  api.scopes = [];
  api.locked = false;
  vi.restoreAllMocks();
  replace.mockReset();
  // jsdom has no Web Animations API and no scrollIntoView, which cmdk calls on the highlight.
  HTMLElement.prototype.animate = vi.fn(() => ({ cancel() {} }) as unknown as Animation);
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
      unobserve() {}
    },
  );
});

describe('ChatPage', () => {
  it('greets the viewer by first name', async () => {
    render(<ChatPage />);
    expect(
      await screen.findByRole('heading', { name: 'What should we work on next, Sam?' }),
    ).toBeInTheDocument();
  });

  it('takes over a message written for a run that ended, once', async () => {
    carryDraft({ text: 'Take the second option', mentions: [] });
    const { unmount } = render(<ChatPage agentSlug="coder" />);
    expect(await composerFor('Coder')).toHaveTextContent('Take the second option');
    unmount();
    render(<ChatPage agentSlug="coder" />);
    expect(await composerFor('Coder')).not.toHaveTextContent('Take the second option');
  });

  it('selects the agent of the newest run', async () => {
    api.runs = [{ id: 'r1', agent_type_id: 'at-reviewer' } as RunWithAttribution];
    render(<ChatPage />);
    expect(await composerFor('Reviewer')).toHaveAttribute(
      'aria-placeholder',
      'Describe the task. Type @ to tag.',
    );
  });

  it('disables the composer for an agent in the address the viewer cannot run', async () => {
    render(<ChatPage agentSlug="locked" />);
    const field = await composerFor('Locked');
    expect(field).toHaveAttribute('aria-disabled', 'true');
    expect(field).toHaveAttribute('aria-placeholder', 'You cannot start Locked');
    expect(
      screen.getByText('Ask an admin for access, or choose another agent.'),
    ).toBeInTheDocument();
  });

  it('starts the run and replaces the page with the run, from=chat, handing over the composer', async () => {
    api.start.mockResolvedValue({ run: { id: 'run-9' }, error: null });
    const user = userEvent.setup();
    render(<ChatPage />);
    const field = await composerFor('Coder');
    await user.type(field, 'Fix the flaky test{Enter}');

    expect(api.start).toHaveBeenCalledWith('at-coder', { task: 'Fix the flaky test' });
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/agents/coder/runs/run-9?from=chat'));
    expect(handedOver('run-9')).toMatchObject({
      own: { loaded: true },
      enter: { layout: 'wide' },
    });
    // The composer stays sending while the run page loads, so a second Enter starts nothing.
    await user.type(field, '{Enter}');
    expect(api.start).toHaveBeenCalledTimes(1);
  });

  it('keeps the message and shows the error when the run does not start', async () => {
    api.start.mockResolvedValue({ run: null, error: 'Budget exhausted.' });
    const user = userEvent.setup();
    render(<ChatPage />);
    const field = await composerFor('Coder');
    await user.type(field, 'Fix the flaky test{Enter}');

    expect(await screen.findByRole('alert')).toHaveTextContent('Budget exhausted.');
    expect(field).toHaveTextContent('Fix the flaky test');
    expect(replace).not.toHaveBeenCalled();
  });

  it('shows an error and lets the viewer send again when the start throws', async () => {
    api.start.mockRejectedValueOnce(new Error('bad body'));
    const user = userEvent.setup();
    render(<ChatPage />);
    await user.type(await composerFor('Coder'), 'Fix it{Enter}');

    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong.');
    expect(screen.getByRole('button', { name: 'Send' })).toBeEnabled();
  });

  it('adds a line with Shift+Enter', async () => {
    const user = userEvent.setup();
    render(<ChatPage />);
    const field = await composerFor('Coder');
    await user.type(field, 'One{Shift>}{Enter}{/Shift}Two');
    // The field keeps a zero-width anchor after a newline, for the caret.
    expect(field.textContent?.replace('\u200B', '')).toBe('One\nTwo');
    expect(api.start).not.toHaveBeenCalled();
  });

  it('lists agents in the picker, an agent the viewer cannot start disabled', async () => {
    const user = userEvent.setup();
    render(<ChatPage />);
    await user.click(await screen.findByRole('button', { name: 'Agent: Coder' }));
    const locked = await screen.findByRole('option', { name: /Locked/ });
    expect(locked).toHaveAttribute('aria-disabled', 'true');
    expect(locked).toHaveTextContent('No access');
    expect(screen.queryByRole('combobox')).toBeNull();
    await user.click(screen.getByRole('option', { name: /Reviewer/ }));
    expect(await composerFor('Reviewer')).toBeInTheDocument();
  });

  it('moves through a short list with the arrow keys, past an agent the viewer cannot start', async () => {
    const user = userEvent.setup();
    render(<ChatPage />);
    await user.click(await screen.findByRole('button', { name: 'Agent: Coder' }));
    expect(await screen.findByRole('listbox', { name: 'Agents' })).toHaveFocus();
    // Reviewer is next. Locked is disabled, so a second ArrowDown stays on Reviewer.
    await user.keyboard('{ArrowDown}{ArrowDown}{Enter}');
    expect(await composerFor('Reviewer')).toBeInTheDocument();
  });

  it('focuses the composer when the page is ready', async () => {
    render(<ChatPage />);
    expect(await composer()).toHaveFocus();
  });

  it('stays put when the viewer leaves while the run starts', async () => {
    let resolve: (v: unknown) => void = () => {};
    api.start.mockReturnValue(new Promise((r) => (resolve = r)));
    const user = userEvent.setup();
    const { unmount } = render(<ChatPage />);
    await user.type(await composerFor('Coder'), 'Fix the flaky test{Enter}');
    unmount();
    resolve({ run: { id: 'run-left' }, error: null });
    await new Promise((r) => setTimeout(r, 0));
    expect(replace).not.toHaveBeenCalled();
    expect(handedOver('run-left')).toBeUndefined();
  });

  it('searches the agents by description from 8 agents up', async () => {
    api.agents = Array.from({ length: 8 }, (_, i) => agent(`a${i}`, `Agent ${i}`));
    api.agents[5] = { ...api.agents[5]!, description: 'Drafts release notes.' };
    const user = userEvent.setup();
    render(<ChatPage />);
    await user.click(await screen.findByRole('button', { name: 'Agent: Agent 0' }));
    await user.type(await screen.findByRole('combobox'), 'release');
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual([
      expect.stringContaining('Agent 5'),
    ]);
    await user.clear(screen.getByRole('combobox'));
    await user.type(screen.getByRole('combobox'), 'nothing like this');
    expect(screen.getByText('No agent matches “nothing like this”.')).toBeInTheDocument();
  });

  it('says that an agent acts for the viewer, and links to its page', async () => {
    api.agents = [{ ...CODER, identityMode: 'delegated' }];
    render(<ChatPage />);
    expect(await screen.findByText('Acts for you, with your access.')).toBeInTheDocument();
    expect(screen.getByText('Coder does things.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'About Coder' })).toHaveAttribute(
      'href',
      '/agents/coder',
    );
  });

  it('says that an agent acts as itself, without a description line when it has none', async () => {
    api.agents = [{ ...CODER, description: '' }];
    render(<ChatPage />);
    expect(await screen.findByText('Acts as itself, with its own access.')).toBeInTheDocument();
    expect(screen.queryByText('Coder does things.')).toBeNull();
  });

  it('names the key that sends once there is text, on a screen with a keyboard', async () => {
    setViewportWidth(VIEWPORT.desktop);
    const user = userEvent.setup();
    render(<ChatPage />);
    const field = await composerFor('Coder');
    expect(screen.queryByText('Enter to send')).toBeNull();
    await user.type(field, 'Fix it');
    expect(screen.getByText('Enter to send')).toBeInTheDocument();
  });

  it('takes the task while the agents load, and sends once they have', async () => {
    let release = () => {};
    api.hold = new Promise<void>((r) => (release = r));
    const user = userEvent.setup();
    render(<ChatPage />);
    expect(
      screen.getByRole('heading', { name: /What should we work on next/ }),
    ).toBeInTheDocument();
    await user.type(await composer(), 'Fix it');
    expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled();
    release();
    await composerFor('Coder');
    expect(screen.getByRole('button', { name: 'Send' })).toBeEnabled();
    expect(await composer()).toHaveTextContent('Fix it');
  });

  it('says that the agents did not load, and reads them again with the typed task kept', async () => {
    let release = () => {};
    api.hold = new Promise<void>((r) => (release = r));
    api.agentsError = 'The session expired.';
    const user = userEvent.setup();
    render(<ChatPage />);
    await user.type(await composer(), 'Fix it');
    release();
    expect(await screen.findByText('Agents did not load')).toBeInTheDocument();
    expect(screen.getByText('The session expired.')).toBeInTheDocument();
    api.agentsError = null;
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    await composerFor('Coder');
    expect(await composer()).toHaveTextContent('Fix it');
  });

  it('shows an error when the agents cannot be read', async () => {
    api.agentsThrow = true;
    render(<ChatPage />);
    expect(await screen.findByText('The agents could not be read.')).toBeInTheDocument();
  });

  it('offers a new agent when there is none and the viewer may create one', async () => {
    api.agents = [];
    api.scopes = ['agents:types:autonomous:write'];
    render(<ChatPage />);
    expect(await screen.findByText('No agents to start yet')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'New agent' })).toHaveAttribute(
      'href',
      '/agents?agent=new',
    );
  });

  it.each([
    ['may not create agents', [], false],
    ['manages agents in git', ['agents:types:autonomous:write'], true],
  ])('sends a viewer who %s to an admin and the Agents list', async (_, scopes, locked) => {
    api.agents = [];
    api.scopes = scopes;
    api.locked = locked;
    render(<ChatPage />);
    expect(await screen.findByText('Ask an admin for access to one.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'View agents' })).toHaveAttribute('href', '/agents');
    expect(screen.queryByRole('link', { name: 'New agent' })).toBeNull();
  });

  it('lists only active agents', async () => {
    api.agents = [{ ...CODER, state: 'provisioning' }, REVIEWER];
    render(<ChatPage />);
    expect(await composerFor('Reviewer')).toBeInTheDocument();
  });
});

describe('the model and the tags of a new run', () => {
  const OWN = 'anthropic/sonnet';
  const coder = {
    ...CODER,
    modelId: OWN,
    frameworkKey: 'claude-code',
    runModelChoice: 'allowed',
    grantScopes: ['inference:invoke', 'inference:anthropic:sonnet:use'],
  } as AgentTypeRow;
  const model = (id: string, name: string) =>
    ({
      id,
      display_name: name,
      family: 'anthropic',
      owned_by: 'Anthropic',
      status: 'available',
      dialects: ['anthropic'],
      capabilities: ['chat'],
    }) as unknown as ModelObject;

  beforeEach(() => {
    api.agents = [coder];
    api.models = [model(OWN, 'Sonnet'), model('anthropic/opus', 'Opus')];
    api.scopes = ['inference:invoke', 'inference:use'];
    api.start.mockResolvedValue({ run: null, error: 'refused' });
    setViewportWidth(VIEWPORT.desktop);
  });

  it('sends the chosen model, and goes back to the agent’s own in one action', async () => {
    const user = userEvent.setup();
    render(<ChatPage />);
    const field = await composerFor('Coder');
    await user.click(await screen.findByRole('button', { name: 'Model: Sonnet' }));
    await user.click(await screen.findByRole('radio', { name: 'Opus' }));
    await user.keyboard('{Escape}');
    await user.type(field, 'Fix it{Enter}');
    expect(api.start).toHaveBeenCalledWith('at-coder', {
      task: 'Fix it',
      model_id: 'anthropic/opus',
    });
    await user.click(screen.getByRole('button', { name: 'Use the agent’s default model' }));
    expect(screen.getByRole('button', { name: 'Model: Sonnet' })).toBeInTheDocument();
  });

  it('has no model button for an agent that runs on its own model only', async () => {
    api.agents = [{ ...coder, runModelChoice: 'fixed' }];
    render(<ChatPage />);
    await composerFor('Coder');
    expect(await screen.findByText('Sonnet')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Model:/ })).not.toBeInTheDocument();
  });

  it('marks the tag a refusal names, keeps the text and asks to remove it', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        Response.json({
          groups: [{ kind: 'skill', items: [{ kind: 'skill', id: 'p/review', label: 'review' }] }],
        }),
      ),
    );
    api.start.mockResolvedValue({
      run: null,
      error: 'refused',
      details: { kind: 'skill', id: 'p/review', label: 'review', reason: 'Not delivered' },
    });
    const user = userEvent.setup();
    render(<ChatPage />);
    const field = await composerFor('Coder');
    await user.type(field, 'Use @');
    await screen.findByRole('option', { name: 'review' });
    await user.keyboard('{Enter}');
    await user.type(field, 'now{Enter}');
    expect(api.start).toHaveBeenCalledWith('at-coder', {
      task: 'Use @review now',
      mentions: [{ kind: 'skill', id: 'p/review', label: 'review' }],
    });
    expect(await screen.findByRole('alert')).toHaveTextContent(
      '“review” cannot be tagged: Not delivered.',
    );
    expect(field).toHaveTextContent('Use @review now');
    expect(field.querySelector('[data-invalid]')).not.toBeNull();
    await user.type(field, '{Enter}');
    expect(api.start).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('alert')).toHaveTextContent('Remove the marked tag');
    vi.unstubAllGlobals();
  });
});
