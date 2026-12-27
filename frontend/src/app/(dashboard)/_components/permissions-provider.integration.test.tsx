/**
 * Integration tests for PermissionsProvider.
 *
 * Strategy:
 * - Renders `<PermissionsProvider>` with a Consumer child that exposes context
 *   values as data-testid elements.
 * - MSW controls GET /api/auth/session responses.
 * - The default auth handler (from test-utils) returns { user, expiresAt }
 *   without permissions; tests that need scopes override with `server.use(...)`.
 */
import { afterEach, describe, it, expect, vi } from 'vitest';
import { render, screen, waitFor, act } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { server } from '@keelgate/test-utils';
import { createSessionUser } from '@keelgate/test-utils/factories/session';
import { Button, Text } from '@keelgate/hades';
import { PermissionsProvider, useSession, useTenantLocked } from './permissions-provider';

// ── Test consumer ─────────────────────────────────────────────────────────────

function Consumer() {
  const { scopes, user, loaded, unread, retry, refresh, tenants, tenantId } = useSession();
  const locked = useTenantLocked();
  return (
    <>
      <Button onClick={refresh}>Read again</Button>
      <Text data-testid="locked">{String(locked)}</Text>
      <Text data-testid="loaded">{String(loaded)}</Text>
      <Text data-testid="unread">{String(unread)}</Text>
      <Button onClick={retry}>Try again</Button>
      <Text data-testid="scopes">{scopes.join(',')}</Text>
      <Text data-testid="user-email">{user?.email ?? 'null'}</Text>
      <Text data-testid="tenants">{JSON.stringify(tenants ?? null)}</Text>
      <Text data-testid="tenant-id">{tenantId ?? 'none'}</Text>
    </>
  );
}

function Scopes({ onScopes }: { onScopes: (scopes: string[]) => void }) {
  onScopes(useSession().scopes);
  return null;
}

function renderProvider() {
  return render(
    <PermissionsProvider>
      <Consumer />
    </PermissionsProvider>,
  );
}

// ── Tests ─────────────────────────────────────────────────────────────────────

describe('PermissionsProvider', () => {
  it('loaded starts as false, becomes true after the fetch resolves', async () => {
    renderProvider();
    expect(screen.getByTestId('loaded').textContent).toBe('false');
    await waitFor(() => {
      expect(screen.getByTestId('loaded').textContent).toBe('true');
    });
  });

  it('extracts scopes from data.permissions.scopes in the response', async () => {
    const user = createSessionUser();
    server.use(
      http.get('/api/auth/session', () =>
        HttpResponse.json({
          user,
          expiresAt: Math.floor(Date.now() / 1000) + 3600,
          permissions: { scopes: ['platform:grants:read', 'platform:grants:write'] },
        }),
      ),
    );

    renderProvider();
    await waitFor(() => {
      expect(screen.getByTestId('scopes').textContent).toBe(
        'platform:grants:read,platform:grants:write',
      );
    });
  });

  it('reads the session again when asked, and keeps the scopes until it is read', async () => {
    let scopes = ['factories:create'];
    server.use(
      http.get('/api/auth/session', () =>
        HttpResponse.json({ user: createSessionUser(), permissions: { scopes } }),
      ),
    );
    renderProvider();
    await waitFor(() => expect(screen.getByTestId('scopes').textContent).toBe('factories:create'));
    scopes = ['factories:create', 'factories:f-1:manage'];
    act(() => screen.getByRole('button', { name: 'Read again' }).click());
    expect(screen.getByTestId('scopes').textContent).toBe('factories:create');
    await waitFor(() =>
      expect(screen.getByTestId('scopes').textContent).toContain('factories:f-1:manage'),
    );
  });

  it('extracts user from data.user in the response', async () => {
    const user = createSessionUser({ email: 'alice@keelgate.test', name: 'Alice' });
    server.use(
      http.get('/api/auth/session', () =>
        HttpResponse.json({
          user,
          expiresAt: Math.floor(Date.now() / 1000) + 3600,
        }),
      ),
    );

    renderProvider();
    await waitFor(() => {
      expect(screen.getByTestId('user-email').textContent).toBe('alice@keelgate.test');
    });
  });

  it('passes on the eligible set and the session tenant', async () => {
    const tenants = [
      { id: 'keelgate-tenant-example', displayName: 'Example Platform', active: true },
      { id: 'keelgate-tenant-example-data', displayName: 'Example Data', active: false },
    ];
    server.use(
      http.get('/api/auth/session', () =>
        HttpResponse.json({
          user: createSessionUser(),
          expiresAt: Math.floor(Date.now() / 1000) + 3600,
          tenants,
          tenantId: 'keelgate-tenant-example',
        }),
      ),
    );

    renderProvider();
    await waitFor(() => {
      expect(screen.getByTestId('tenants').textContent).toBe(JSON.stringify(tenants));
    });
    expect(screen.getByTestId('tenant-id').textContent).toBe('keelgate-tenant-example');
  });

  it('gives an empty eligible set when the session has none', async () => {
    renderProvider();
    await waitFor(() => {
      expect(screen.getByTestId('loaded').textContent).toBe('true');
    });
    expect(screen.getByTestId('tenants').textContent).toBe('[]');
  });

  it('reports a locked tenant when the session says API authoring is off', async () => {
    server.use(
      http.get('/api/auth/session', () =>
        HttpResponse.json({
          user: createSessionUser(),
          expiresAt: Math.floor(Date.now() / 1000) + 3600,
          apiAuthoring: false,
        }),
      ),
    );

    renderProvider();
    expect(screen.getByTestId('locked').textContent).toBe('false');
    await waitFor(() => {
      expect(screen.getByTestId('locked').textContent).toBe('true');
    });
  });

  it('treats a session without apiAuthoring as unlocked', async () => {
    renderProvider();
    await waitFor(() => {
      expect(screen.getByTestId('loaded').textContent).toBe('true');
    });
    expect(screen.getByTestId('locked').textContent).toBe('false');
  });

  it('fails open: scopes = [], loaded = true when session returns non-ok (401)', async () => {
    server.use(http.get('/api/auth/session', () => new HttpResponse(null, { status: 401 })));

    renderProvider();
    await waitFor(() => {
      expect(screen.getByTestId('loaded').textContent).toBe('true');
    });
    expect(screen.getByTestId('scopes').textContent).toBe('');
    expect(screen.getByTestId('user-email').textContent).toBe('null');
  });

  it('fails open: scopes = [], loaded = true when fetch throws a network error', async () => {
    server.use(http.get('/api/auth/session', () => HttpResponse.error()));

    renderProvider();
    await waitFor(() => {
      expect(screen.getByTestId('loaded').textContent).toBe('true');
    });
    expect(screen.getByTestId('scopes').textContent).toBe('');
    expect(screen.getByTestId('user-email').textContent).toBe('null');
  });

  it('does not call the session endpoint more than once on re-render', async () => {
    let callCount = 0;
    server.use(
      http.get('/api/auth/session', () => {
        callCount += 1;
        return HttpResponse.json({
          user: createSessionUser(),
          expiresAt: Math.floor(Date.now() / 1000) + 3600,
        });
      }),
    );

    const { rerender } = renderProvider();

    await waitFor(() => {
      expect(screen.getByTestId('loaded').textContent).toBe('true');
    });

    rerender(
      <PermissionsProvider>
        <Consumer />
      </PermissionsProvider>,
    );

    expect(callCount).toBe(1);
  });

  describe('permissions that cannot be read', () => {
    const user = createSessionUser();
    const expiresAt = Math.floor(Date.now() / 1000) + 10 * 60;
    const answers = (...list: (object | number)[]) =>
      server.use(
        http.get('/api/auth/session', () => {
          const next = list.length > 1 ? list.shift()! : list[0]!;
          return typeof next === 'number'
            ? new HttpResponse(null, { status: next })
            : HttpResponse.json({ user, expiresAt, ...next });
        }),
      );
    const READ = { permissions: { scopes: ['agents:read'] } };
    const UNREAD = { permissions: { scopes: [], unread: true } };
    const shows = (id: string, text: string) =>
      waitFor(() => expect(screen.getByTestId(id).textContent).toBe(text));

    // A short wait stands for the long ones.
    const hurry = () => {
      const real = globalThis.setTimeout;
      vi.spyOn(globalThis, 'setTimeout').mockImplementation(((cb: () => void, ms?: number) =>
        real(cb, ms !== undefined && ms >= 5000 ? 100 : ms)) as typeof setTimeout);
    };
    afterEach(() => vi.restoreAllMocks());

    it('says so, allows nothing and reads them again on request', async () => {
      answers(UNREAD, READ);
      renderProvider();
      await shows('unread', 'true');
      expect(screen.getByTestId('scopes').textContent).toBe('');
      await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
      await shows('scopes', 'agents:read');
      expect(screen.getByTestId('unread').textContent).toBe('false');
    });

    it('tries again by itself, also when the console itself did not answer', async () => {
      hurry();
      answers(502, UNREAD, READ);
      renderProvider();
      await shows('unread', 'true');
      await shows('scopes', 'agents:read');
    });

    it('keeps what is known when a later read fails, and takes what the next one says', async () => {
      hurry();
      answers(READ, UNREAD, 502, { permissions: { scopes: ['events:read'] } });
      const seen = new Set<string>();
      render(
        <PermissionsProvider>
          <Scopes onScopes={(scopes) => seen.add(scopes.join(','))} />
        </PermissionsProvider>,
      );
      await waitFor(() => expect(seen).toContain('events:read'));
      // Empty once, before the first answer.
      expect([...seen]).toEqual(['', 'agents:read', 'events:read']);
    });

    it('forgets them when another person answers', async () => {
      hurry();
      answers(READ, { ...UNREAD, user: { ...user, sub: 'somebody-else' } });
      renderProvider();
      await shows('scopes', 'agents:read');
      await shows('unread', 'true');
      expect(screen.getByTestId('scopes').textContent).toBe('');
    });
  });

  describe('timer scheduling', () => {
    // Fake ID returned in place of a real timer — lets us verify clearTimeout
    // receives the right handle without scheduling a real 6-minute timer.
    const FAKE_TIMER_ID = 9_999_999 as unknown as ReturnType<typeof setTimeout>;

    it('does not schedule a timer when expiresAt is absent from the response', async () => {
      const setTimeoutSpy = vi.spyOn(globalThis, 'setTimeout');
      server.use(
        http.get('/api/auth/session', () => HttpResponse.json({ user: createSessionUser() })),
      );

      renderProvider();
      await waitFor(() => expect(screen.getByTestId('loaded').textContent).toBe('true'));

      const longTimerCall = setTimeoutSpy.mock.calls.find(
        ([, delay]) => typeof delay === 'number' && delay > 5 * 60 * 1000,
      );
      expect(longTimerCall).toBeUndefined();

      setTimeoutSpy.mockRestore();
    });

    it('does not schedule a timer when expiresAt is ≤5 minutes away', async () => {
      const setTimeoutSpy = vi.spyOn(globalThis, 'setTimeout');
      const expiresAt = Math.floor(Date.now() / 1000) + 4 * 60;
      server.use(
        http.get('/api/auth/session', () =>
          HttpResponse.json({ user: createSessionUser(), expiresAt }),
        ),
      );

      renderProvider();
      await waitFor(() => expect(screen.getByTestId('loaded').textContent).toBe('true'));

      const longTimerCall = setTimeoutSpy.mock.calls.find(
        ([, delay]) => typeof delay === 'number' && delay > 5 * 60 * 1000,
      );
      expect(longTimerCall).toBeUndefined();

      setTimeoutSpy.mockRestore();
    });

    it('schedules a re-fetch when expiresAt is >5 minutes away', async () => {
      let capturedCallback: (() => void) | null = null;
      const origSetTimeout = globalThis.setTimeout;
      vi.spyOn(globalThis, 'setTimeout').mockImplementation(((cb: () => void, delay?: number) => {
        if (typeof delay === 'number' && delay > 5 * 60 * 1000) {
          capturedCallback = cb;
          return FAKE_TIMER_ID;
        }
        return origSetTimeout(cb, delay);
      }) as typeof setTimeout);

      const expiresAt = Math.floor(Date.now() / 1000) + 10 * 60;
      server.use(
        http.get('/api/auth/session', () =>
          HttpResponse.json({ user: createSessionUser(), expiresAt }),
        ),
      );

      renderProvider();
      await waitFor(() => expect(screen.getByTestId('loaded').textContent).toBe('true'));
      expect(capturedCallback).not.toBeNull();

      let refetchCount = 0;
      server.use(
        http.get('/api/auth/session', () => {
          refetchCount++;
          return HttpResponse.json({ user: createSessionUser() });
        }),
      );

      await act(async () => {
        capturedCallback!();
      });
      await waitFor(() => expect(refetchCount).toBe(1));

      vi.mocked(globalThis.setTimeout).mockRestore();
    });

    it('cancels the timer on unmount', async () => {
      let capturedCallback: (() => void) | null = null;
      const origSetTimeout = globalThis.setTimeout;
      vi.spyOn(globalThis, 'setTimeout').mockImplementation(((cb: () => void, delay?: number) => {
        if (typeof delay === 'number' && delay > 5 * 60 * 1000) {
          capturedCallback = cb;
          return FAKE_TIMER_ID;
        }
        return origSetTimeout(cb, delay);
      }) as typeof setTimeout);
      const clearTimeoutSpy = vi.spyOn(globalThis, 'clearTimeout');

      const expiresAt = Math.floor(Date.now() / 1000) + 10 * 60;
      server.use(
        http.get('/api/auth/session', () =>
          HttpResponse.json({ user: createSessionUser(), expiresAt }),
        ),
      );

      const { unmount } = renderProvider();
      await waitFor(() => expect(screen.getByTestId('loaded').textContent).toBe('true'));
      expect(capturedCallback).not.toBeNull();

      unmount();
      expect(clearTimeoutSpy).toHaveBeenCalledWith(FAKE_TIMER_ID);

      clearTimeoutSpy.mockRestore();
      vi.mocked(globalThis.setTimeout).mockRestore();
    });
  });
});
