/**
 * Integration tests for Setup: the key that is asked for, the command it goes into, and the watch
 * for its first request.
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { POLL_MS, WATCH_MS } from '../_hooks/use-first-request';
import { SetupTab, type SetupTabProps } from './setup-tab';
import { CREATED_PAT, SETUP_MODELS, SETUP_SCOPES } from './gateway-mock-data';

const create = vi.fn<SetupTabProps['create']>(async () => ({ ok: true, pat: CREATED_PAT }));

/** Answers the watch, and records which keys it asked about. */
function requests(count: () => number) {
  const asked: (string | null)[] = [];
  server.use(
    http.get('*/api/usage/stats', ({ request }) => {
      asked.push(new URL(request.url).searchParams.get('token'));
      return HttpResponse.json({ requests: count() });
    }),
  );
  return asked;
}

const hidden = (value: boolean) => {
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue(value ? 'hidden' : 'visible');
};
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

async function makeCommand(over: Partial<SetupTabProps> = {}) {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  renderWithProviders(
    <SetupTab scopes={SETUP_SCOPES} models={SETUP_MODELS} create={create} {...over} />,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Create key and show the command' }));
  await pass(0);
}

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  create.mockClear();
});

describe('Setup', () => {
  it('makes a key for the tool and the model, and puts it in the command', async () => {
    requests(() => 0);
    await makeCommand();
    expect(create).toHaveBeenCalledWith({
      name: 'Claude Code on macOS or Linux',
      expires_in_days: 90,
      scopes: ['inference:invoke', 'inference:list', 'inference:anthropic:use'],
    });
    expect(document.body.textContent).toContain(`ANTHROPIC_AUTH_TOKEN=`);
    expect(document.body.textContent).toContain(CREATED_PAT.token);
    expect(window.location.href).not.toContain(CREATED_PAT.token);
    expect(JSON.stringify({ ...window.localStorage, ...window.sessionStorage })).not.toContain(
      CREATED_PAT.token,
    );
  });

  it('writes the PowerShell command for Windows and the chosen expiry', async () => {
    requests(() => 0);
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Windows NT 10.0)');
    vi.useFakeTimers({ shouldAdvanceTime: true });
    renderWithProviders(<SetupTab scopes={SETUP_SCOPES} models={SETUP_MODELS} create={create} />);
    fireEvent.change(screen.getByRole('combobox', { name: /expires/ }), {
      target: { value: '30' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Create key and show the command' }));
    await pass(0);
    expect(create).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Claude Code on Windows', expires_in_days: 30 }),
    );
    expect(document.body.textContent).toContain('SetEnvironmentVariable');
  });

  it('shows a refusal and no command', async () => {
    await makeCommand({
      create: async () => ({ ok: false, status: 403, message: 'Scope not allowed' }),
    });
    expect(screen.getByText('Scope not allowed')).toBeInTheDocument();
    expect(screen.getByText('The command appears here.')).toBeInTheDocument();
  });

  it('asks about the new key until its first request, then stops', async () => {
    let count = 0;
    const asked = requests(() => count);
    await makeCommand();
    expect(screen.getByRole('status')).toHaveTextContent('Waiting for the first request');
    await pass(POLL_MS);
    expect(asked.length).toBeGreaterThan(1);
    expect(new Set(asked)).toEqual(new Set([CREATED_PAT.id]));

    count = 1;
    await pass(POLL_MS);
    await vi.waitFor(() =>
      expect(screen.getByRole('status')).toHaveTextContent('The first request arrived.'),
    );
    const total = asked.length;
    await pass(POLL_MS * 3);
    expect(asked).toHaveLength(total);
  });

  it('does not ask while the tab is hidden, and asks as soon as it shows again', async () => {
    const asked = requests(() => 0);
    hidden(true);
    await makeCommand();
    await pass(POLL_MS * 3);
    expect(asked).toHaveLength(0);
    hidden(false);
    act(() => void document.dispatchEvent(new Event('visibilitychange')));
    await vi.waitFor(() => expect(asked).toHaveLength(1));
  });

  it('stops after ten minutes and checks again on request', async () => {
    let count = 0;
    const asked = requests(() => count);
    await makeCommand();
    await pass(WATCH_MS + POLL_MS);
    await vi.waitFor(() =>
      expect(screen.getByRole('status')).toHaveTextContent('No request with this key yet.'),
    );
    const total = asked.length;
    await pass(POLL_MS * 3);
    expect(asked).toHaveLength(total);

    count = 1;
    fireEvent.click(screen.getByRole('button', { name: 'Check again' }));
    await vi.waitFor(() =>
      expect(screen.getByRole('status')).toHaveTextContent('The first request arrived.'),
    );
  });
});
