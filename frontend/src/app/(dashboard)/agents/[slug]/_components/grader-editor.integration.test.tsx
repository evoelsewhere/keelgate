import { describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { GraderEditor } from './grader-editor';
import { graderFleet } from './agent-grades-mock-data';

const detail = {
  ...graderFleet().detail['ci-read']!,
  origin: 'console' as const,
  revision: 4,
};

const SYSTEM_ONE = { model: 'openai/system-one', display_name: 'System One', kind: 'decision' };
const CHAT = { model: 'acme/chat-large', display_name: 'Chat Large', kind: 'chat' };

function serveModels(models = [SYSTEM_ONE]) {
  server.use(http.get('/api/agents/types/at-1/grader-models', () => HttpResponse.json({ models })));
}

function render(props: Partial<Parameters<typeof GraderEditor>[0]> = {}) {
  const onSaved = vi.fn();
  renderWithProviders(
    <GraderEditor agentTypeId="at-1" onClose={vi.fn()} onSaved={onSaved} {...props} />,
  );
  return onSaved;
}

describe('GraderEditor', () => {
  it('creates a Grader with one yes or no question', async () => {
    serveModels();
    let sent: unknown;
    server.use(
      http.post('/api/agents/types/at-1/graders', async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({}, { status: 201 });
      }),
    );
    const onSaved = render();

    await userEvent.type(screen.getByLabelText('What it checks'), 'Runs the tests');
    await userEvent.type(screen.getByLabelText('Name'), 'tests-run');
    await screen.findByRole('option', { name: 'System One' });
    await userEvent.selectOptions(screen.getByLabelText('Model'), 'openai/system-one');
    await userEvent.type(screen.getByLabelText('What to ask about a run'), 'Tests run?');
    await userEvent.click(screen.getByRole('button', { name: 'Create Grader' }));

    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('tests-run'));
    expect(sent).toEqual({
      name: 'tests-run',
      description: 'Runs the tests',
      model: 'openai/system-one',
      min_pass_rate: null,
      threshold: null,
      questions: [{ name: 'tests-run', type: 'boolean', question: 'Tests run?', expect: true }],
    });
  });

  it('puts each refusal at its question and field', async () => {
    serveModels();
    server.use(
      http.post('/api/agents/types/at-1/graders', () =>
        HttpResponse.json(
          {
            code: 'invalid_grader',
            message: 'bad',
            details: {
              errors: [
                { question: null, field: 'description', message: 'is required' },
                { question: 0, field: 'question', message: 'must be asked' },
              ],
            },
          },
          { status: 422 },
        ),
      ),
    );
    render();

    await userEvent.click(screen.getByRole('button', { name: 'Create Grader' }));

    expect(await screen.findByText('Must be asked')).toBeInTheDocument();
    expect(screen.getByLabelText('What to ask about a run')).toHaveAccessibleDescription(
      'Must be asked',
    );
    expect(screen.getByLabelText('What it checks')).toHaveAccessibleDescription('Required.');
  });

  it('groups the models by kind and says how the confidence of a chat model is read', async () => {
    serveModels([SYSTEM_ONE, CHAT]);
    render();
    const chat = await screen.findByRole('option', { name: 'Chat Large' });
    expect(chat.closest('optgroup')).toHaveAttribute(
      'label',
      'Chat models, which state their own confidence',
    );
    const model = screen.getByLabelText('Model');
    await userEvent.selectOptions(model, 'openai/system-one');
    expect(model).not.toHaveAccessibleDescription(/chat model/);
    await userEvent.selectOptions(model, 'acme/chat-large');
    expect(model).toHaveAccessibleDescription(/it states its own confidence/);
  });

  it('says what to do when no model can grade', async () => {
    serveModels([]);
    render();
    expect(await screen.findByText('No model can grade yet.')).toBeInTheDocument();
  });

  it('keeps what was typed on a stale save and loads the new state on request', async () => {
    serveModels();
    server.use(
      http.put('/api/agents/types/at-1/graders/ci-read', () =>
        HttpResponse.json({ code: 'conflict', message: 'changed' }, { status: 409 }),
      ),
      http.get('/api/agents/types/at-1/graders/ci-read', () =>
        HttpResponse.json({ ...detail, description: 'Theirs', revision: 5 }),
      ),
    );
    render({ grader: detail });
    const title = screen.getByLabelText('What it checks');
    await userEvent.clear(title);
    await userEvent.type(title, 'Mine');

    await userEvent.click(screen.getByRole('button', { name: 'Save changes' }));

    expect(await screen.findByText(/Someone else changed this Grader/)).toBeInTheDocument();
    expect(title).toHaveValue('Mine');
    await userEvent.click(screen.getByRole('button', { name: 'Discard my changes and load it' }));
    await waitFor(() => expect(title).toHaveValue('Theirs'));
  });

  it('says that a changed question makes a new version', async () => {
    serveModels();
    render({ grader: detail });
    expect(screen.queryByText(/makes a new version/)).not.toBeInTheDocument();
    await userEvent.type(screen.getAllByLabelText('What to ask about a run')[0]!, ' Now?');
    expect(screen.getByText(/makes a new version/)).toBeInTheDocument();
  });
});

describe('closing the Grader editor', () => {
  it('asks before it drops what was typed, and only then', async () => {
    serveModels();
    const onClose = vi.fn();
    render({ onClose });
    await userEvent.type(screen.getByLabelText('What it checks'), 'Runs the tests');
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onClose).not.toHaveBeenCalled();
    await userEvent.click(await screen.findByRole('button', { name: 'Discard changes' }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('closes an untouched one at once', async () => {
    serveModels();
    const onClose = vi.fn();
    render({ grader: detail, onClose });
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
