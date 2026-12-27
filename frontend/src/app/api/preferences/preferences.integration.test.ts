/** Integration tests for reading the preferences. MSW stands in for identity. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { delay, http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({ config: { keelgateApiUrl: 'http://test-identity' } }));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-access-token' }),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { getPreferences, readPreferences } from '../../(dashboard)/_preferences/preferences-server';
import {
  mergeWithDefaults,
  PREFERENCE_DEFAULTS,
} from '../../(dashboard)/_preferences/preferences.schema';
import { GET } from './route';

const STORED = { runPanes: { runs: 300 } };
const answer = (respond: () => Response | Promise<Response>) =>
  server.use(http.get('http://test-identity/identity/preferences', respond));
const get = () => GET(new NextRequest('http://localhost/api/preferences'));

describe('reading the preferences', () => {
  beforeEach(() => answer(() => HttpResponse.json(STORED)));

  it('gives the browser and the page what is stored', async () => {
    expect(await (await get()).json()).toEqual(STORED);
    expect(await readPreferences('token')).toEqual(mergeWithDefaults(STORED));
  });

  it('tells a document that could not be read from an empty one', async () => {
    answer(() => HttpResponse.json({}));
    expect((await get()).status).toBe(200);
    expect(await readPreferences('token')).toEqual(PREFERENCE_DEFAULTS);

    answer(() => HttpResponse.json({}, { status: 503 }));
    expect((await get()).status).toBe(502);
    expect(await readPreferences('token')).toBeNull();
    expect(await getPreferences('token')).toEqual(PREFERENCE_DEFAULTS);
  });

  it('waits longer for the browser than for a page', async () => {
    answer(async () => {
      await delay(800);
      return HttpResponse.json(STORED);
    });
    expect(await readPreferences('token')).toBeNull();
    expect(await (await get()).json()).toEqual(STORED);
  });
});
