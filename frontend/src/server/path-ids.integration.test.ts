/**
 * An id from a request stays one part of a service's path: it is encoded, and an
 * id the URL parser would resolve ('', '.', '..') is answered as not found.
 */
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';
import { createSessionPayload } from '@keelgate/test-utils/factories/session';

vi.mock('@keelgate/server/config', () => ({
  config: {
    keelgateAgentsUrl: 'http://agents',
    keelgateTriggersUrl: 'http://triggers/api/v1',
    inferenceGatewayUrl: 'http://inference',
  },
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(async () => createSessionPayload({})),
  isSessionValid: () => true,
}));

import * as agents from './agents-client';
import * as configurations from './configurations-client';
import * as environments from './environments-client';
import * as evals from './evals-client';
import * as memories from './memories-client';
import * as triggers from './triggers-client';
import * as runRoute from '../app/api/agents/runs/[runId]/route';
import * as frontRoute from '../app/api/agents/runs/[runId]/front/route';
import * as interruptRoute from '../app/api/agents/runs/[runId]/interrupt/route';
import * as runAgainRoute from '../app/api/agents/runs/[runId]/run-again/route';
import * as messagesRoute from '../app/api/agents/runs/[runId]/messages/route';
import * as usageRoute from '../app/api/agents/runs/[runId]/usage/route';
import * as draftRoute from '../app/api/agents/types/drafts/[id]/route';
import * as typeRoute from '../app/api/agents/types/[typeId]/route';
import * as accessRoute from '../app/api/agents/types/[typeId]/effective-access/route';
import * as typeRunsRoute from '../app/api/agents/types/[typeId]/runs/route';

const SLASH = '../other/x?y#z';
const ENCODED = '..%2Fother%2Fx%3Fy%23z';

let paths: string[] = [];
beforeEach(() => {
  paths = [];
  server.use(
    http.all(/^http:\/\/(agents|triggers|inference)\//, ({ request }) => {
      paths.push(new URL(request.url).pathname);
      return HttpResponse.json({ agent_types: [] });
    }),
  );
});

const calls: [string, (id: string) => Promise<unknown>][] = [
  ['effective access', (id) => agents.fetchEffectiveAccess('t', id)],
  [
    'run event stream',
    async (id) => agents.openRunEventStream('t', id, null, new AbortController().signal),
  ],
  ['run grades', (id) => agents.fetchRunGrades('t', id)],
  ['run link chain', (id) => agents.fetchRunLinkChain('t', id)],
  ['graders', (id) => agents.fetchAgentGraders('t', id)],
  ['grader of an agent', (id) => agents.fetchAgentGrader('t', id, 'n')],
  ['grader by name', (id) => agents.fetchAgentGrader('t', 'a', id)],
  ['versions of an agent', async (id) => configurations.listConfigurations('t', id)],
  ['restore of an agent', async (id) => configurations.restoreConfiguration('t', id, 'd')],
  ['restore of a version', async (id) => configurations.restoreConfiguration('t', 'a', id)],
  ['run configuration', async (id) => configurations.runConfiguration('t', id)],
  ['evals', async (id) => evals.readEvals('t', id)],
  ['eval case', async (id) => evals.removeCase('t', id)],
  ['comparison', async (id) => evals.stopTrial('t', id)],
  ['run memories', async (id) => memories.runMemories('t', id)],
  ['memory change', async (id) => memories.changeMemory('t', id, { version: 1 })],
  ['environment update', (id) => environments.updateEnvironment('t', id, {} as never)],
  ['environment delete', (id) => environments.deleteEnvironment('t', id)],
  ['trigger source update', (id) => triggers.updateSource('t', id, {} as never)],
  ['trigger source delete', (id) => triggers.deleteSource('t', id)],
  ['trigger source event types', (id) => triggers.sourceEventTypes('t', id)],
  ['provider event types', (id) => triggers.providerEventTypes('t', id)],
  ['provider fields', (id) => triggers.providerFields('t', id, {} as never)],
  ['trigger update', (id) => triggers.updateTrigger('t', id, {} as never)],
  ['trigger delete', (id) => triggers.deleteTrigger('t', id)],
  ['trigger fire', (id) => triggers.fireTrigger('t', id, {} as never)],
  ['redeliver', (id) => triggers.redeliverDelivery('t', id)],
  ['delivery', (id) => triggers.getDelivery('t', id)],
];

describe.each(calls)('%s', (_name, call) => {
  it('keeps an id with a slash one path segment', async () => {
    await call(SLASH);

    expect(paths).toHaveLength(1);
    expect(paths[0]).toContain(ENCODED);
  });

  it.each(['', '.', '..'])('calls nothing for the id %j', async (id) => {
    await expect(call(id)).rejects.toMatchObject({ status: 404 });

    expect(paths).toEqual([]);
  });
});

type Handler = (req: NextRequest, context: { params: Promise<never> }) => Promise<Response>;

const routes: [string, unknown, string, string][] = [
  ['run', runRoute.GET, 'GET', 'runId'],
  ['run delete', runRoute.DELETE, 'DELETE', 'runId'],
  ['interrupt', interruptRoute.POST, 'POST', 'runId'],
  ['move to the front', frontRoute.POST, 'POST', 'runId'],
  ['run again', runAgainRoute.POST, 'POST', 'runId'],
  ['message', messagesRoute.POST, 'POST', 'runId'],
  ['run usage', usageRoute.GET, 'GET', 'runId'],
  ['draft', draftRoute.GET, 'GET', 'id'],
  ['draft update', draftRoute.PATCH, 'PATCH', 'id'],
  ['draft delete', draftRoute.DELETE, 'DELETE', 'id'],
  ['agent', typeRoute.GET, 'GET', 'typeId'],
  ['agent effective access', accessRoute.GET, 'GET', 'typeId'],
  ['agent runs', typeRunsRoute.GET, 'GET', 'typeId'],
];

describe.each(routes)('the %s route', (_name, handler, method, param) => {
  function call(id: string) {
    const body =
      method === 'GET' || method === 'DELETE' ? undefined : '{"content":"hi","payload":{}}';
    return (handler as Handler)(new NextRequest('https://portal.test/api', { method, body }), {
      params: Promise.resolve({ [param]: id }) as Promise<never>,
    });
  }

  it('keeps an id with a slash one path segment', async () => {
    await call(SLASH);

    expect(paths[0]).toContain(ENCODED);
  });

  it('answers 404 for a dot segment and sends none', async () => {
    const res = await call('..');

    expect(res.status).toBe(404);
    // An agent route may still list the agents, to look the value up as a slug.
    expect(paths.filter((path) => path !== '/api/v1/agent-types')).toEqual([]);
  });
});
