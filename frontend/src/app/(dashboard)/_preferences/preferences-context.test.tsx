/** What the two layouts that hold preferences know of each other's changes. */
import { beforeEach, describe, expect, it } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { Button } from '@keelgate/hades';
import { server } from '@keelgate/test-utils';
import { PreferencesProvider, usePreferences } from './preferences-context';
import { PREFERENCE_DEFAULTS } from './preferences.schema';

function Width() {
  const { preferences, updatePreferences } = usePreferences();
  return (
    <Button
      onClick={() =>
        updatePreferences((p) => ({
          ...p,
          runPanes: { ...p.runPanes, runs: p.runPanes.runs + 40 },
        }))
      }
    >
      {preferences.runPanes.runs}
    </Button>
  );
}

const page = (
  <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
    <Width />
  </PreferencesProvider>
);

describe('PreferencesProvider', () => {
  beforeEach(() => {
    server.use(http.put('/api/preferences', () => HttpResponse.json({})));
  });

  it('starts a page that Back brings back with what was changed since it was first drawn', async () => {
    const first = render(page);
    await userEvent.click(screen.getByRole('button', { name: '248' }));
    first.unmount();
    render(page);
    expect(screen.getByRole('button', { name: '288' })).toBeInTheDocument();
  });

  it('puts a change into what is stored, not the defaults over it', async () => {
    const saved: unknown[] = [];
    const stored = { dashboard: { widgets: [{ id: 'queue', size: 'full' }] } };
    server.use(
      http.get('/api/preferences', () => HttpResponse.json(stored)),
      http.put('/api/preferences', async ({ request }) => {
        saved.push(await request.json());
        return new HttpResponse(null, { status: 204 });
      }),
    );
    render(page);
    await userEvent.click(screen.getByRole('button', { name: '248' }));
    await waitFor(() => expect(saved).toEqual([{ ...stored, runPanes: { runs: 288 } }]), {
      timeout: 4000,
    });
  });

  it('starts with what the server read when nothing was changed', () => {
    const first = render(page);
    first.unmount();
    render(page);
    expect(screen.getByRole('button', { name: '248' })).toBeInTheDocument();
  });
});
