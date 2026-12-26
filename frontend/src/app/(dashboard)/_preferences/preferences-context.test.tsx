/** What the two layouts that hold preferences know of each other's changes. */
import { beforeEach, describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { Button } from '@keelgate/hades';
import { server } from '@keelgate/test-utils';
import {
  forgetLatestPreferences,
  PreferencesProvider,
  usePreferences,
} from './preferences-context';
import { PREFERENCE_DEFAULTS } from './preferences.schema';

function Width() {
  const { preferences, updatePreferences } = usePreferences();
  return (
    <Button
      onClick={() =>
        updatePreferences((p) => ({ ...p, runPanes: { ...p.runPanes, runs: p.runPanes.runs + 40 } }))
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
    forgetLatestPreferences();
    server.use(http.put('/api/preferences', () => HttpResponse.json({})));
  });

  it('starts a page that Back brings back with what was changed since it was first drawn', async () => {
    const first = render(page);
    await userEvent.click(screen.getByRole('button', { name: '248' }));
    first.unmount();
    render(page);
    expect(screen.getByRole('button', { name: '288' })).toBeInTheDocument();
  });

  it('starts with what the server read when nothing was changed', () => {
    const first = render(page);
    first.unmount();
    render(page);
    expect(screen.getByRole('button', { name: '248' })).toBeInTheDocument();
  });
});
