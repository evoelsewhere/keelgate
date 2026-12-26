/** Integration tests for the eval routes of the BFF. MSW stands in for keelgate-agents. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { keelgateAgentsUrl: 'http://test-agents' },
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(async () => ({ accessToken: 'test-access-token', tenantId: 't' })),
  isSessionValid: vi.fn(),
}));

import { isSessionValid } from '@keelgate/server/session';
import * as evals from './route';
import * as gate from './gate/route';
import * as cases from './cases/route';
import * as trials from './trials/route';
import * as oneCase from '../../../eval-cases/[id]/route';
import * as prepare from '../../../eval-cases/[id]/prepare/route';
import * as oneTrial from '../../../eval-trials/[id]/route';
import * as stop from '../../../eval-trials/[id]/stop/route';
import * as dreams from '../../../memories/dreams/route';
import * as agent from '../route';

const API = 'http://test-agents/api/v1';
type Handler = (req: NextRequest, context: never) => Promise<Response>;

const call = (handler: unknown, method: string, params: object, body?: unknown) =>
  (handler as Handler)(
    new NextRequest('http://localhost/api/agents', {
      method,
      ...(body !== undefined && { body: JSON.stringify(body) }),
    }),
    { params: Promise.resolve(params) } as never,
  );

beforeEach(() => {
  vi.mocked(isSessionValid).mockReturnValue(true);
});

const TYPE = { typeId: 'at-1' };
const ID = { id: 'x-1' };

const ROUTES: [string, unknown, string, object, unknown, string, number][] = [
  ['evals', evals.GET, 'GET', TYPE, undefined, '/agent-types/at-1/evals', 200],
  ['gate', gate.PUT, 'PUT', TYPE, { gate: 'warn' }, '/agent-types/at-1/evals/gate', 204],
  ['new case', cases.POST, 'POST', TYPE, { name: 'A' }, '/agent-types/at-1/evals/cases', 201],
  ['compare', trials.POST, 'POST', TYPE, { limit_usd: 5 }, '/agent-types/at-1/evals/trials', 201],
  ['change case', oneCase.PUT, 'PUT', ID, { revision: 1 }, '/eval-cases/x-1', 200],
  ['remove case', oneCase.DELETE, 'DELETE', ID, undefined, '/eval-cases/x-1', 204],
  ['prepare', prepare.POST, 'POST', ID, undefined, '/eval-cases/x-1/prepare', 202],
  ['comparison', oneTrial.GET, 'GET', ID, undefined, '/eval-trials/x-1', 200],
  ['stop', stop.POST, 'POST', ID, undefined, '/eval-trials/x-1/stop', 200],
  ['tidying', dreams.GET, 'GET', {}, undefined, '/memories/dreams', 200],
  ['set tidying', dreams.PUT, 'PUT', {}, { hour: 3 }, '/memories/dreams', 204],
];

describe.each(ROUTES)('%s', (_name, handler, method, params, body, path, status) => {
  it('sends the body on and answers with its status', async () => {
    const seen: unknown[] = [];
    server.use(
      http.all(`${API}/*`, async ({ request }) => {
        const text = await request.text();
        seen.push([request.method, request.url, text ? JSON.parse(text) : undefined]);
        return status === 204
          ? new HttpResponse(null, { status })
          : HttpResponse.json({ ok: true }, { status });
      }),
    );
    const res = await call(handler, method, params, body);
    expect(res.status).toBe(status);
    expect(seen).toEqual([[method, `${API}${path}`, body]]);
  });

  it('passes a refusal through and answers 401 without a session', async () => {
    server.use(
      http.all(`${API}/*`, () =>
        HttpResponse.json({ code: 'conflict', message: 'not now' }, { status: 409 }),
      ),
    );
    const res = await call(handler, method, params, body);
    expect(res.status).toBe(409);
    expect(await res.json()).toEqual({ code: 'conflict', message: 'not now' });
    vi.mocked(isSessionValid).mockReturnValue(false);
    expect((await call(handler, method, params, body)).status).toBe(401);
  });
});

it('keeps the verdict of an edit that the gate holds back', async () => {
  server.use(
    http.get(`${API}/agent-types/at-1`, () => HttpResponse.json({ id: 'at-1' })),
    http.patch(`${API}/agent-types/at-1`, () =>
      HttpResponse.json(
        { code: 'untried_version', message: 'held', details: { verdict: 'worse', secret: 1 } },
        { status: 409 },
      ),
    ),
  );
  const res = await call(agent.PATCH, 'PATCH', TYPE, { system_prompt: 'New' });
  expect(res.status).toBe(409);
  expect(await res.json()).toEqual({
    code: 'untried_version',
    message: 'held',
    details: { verdict: 'worse' },
  });
});
