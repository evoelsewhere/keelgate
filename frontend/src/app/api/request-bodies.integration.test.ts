/**
 * Every BFF route that needs a JSON object answers 400 bad_request to anything
 * else, and calls no platform service then.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: new Proxy({}, { get: () => 'http://upstream.test' }),
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi
    .fn()
    .mockResolvedValue({ accessToken: 'token', tenantId: 'acme', user: { email: 'a@b.test' } }),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import * as environments from './agents/environments/route';
import * as environment from './agents/environments/[id]/route';
import * as connections from './connections/route';
import * as connection from './connections/[name]/route';
import * as mcpServers from './mcp-servers/route';
import * as mcpServer from './mcp-servers/[name]/route';
import * as mcpTest from './mcp-servers/test/route';
import * as oauthClients from './oauth-clients/route';
import * as oauthClient from './oauth-clients/[name]/route';
import * as messages from './agents/runs/[runId]/messages/route';
import * as agentTypes from './agents/types/route';
import * as agentType from './agents/types/[typeId]/route';
import * as agentRuns from './agents/types/[typeId]/runs/route';
import * as drafts from './agents/types/drafts/route';
import * as draft from './agents/types/drafts/[id]/route';
import * as effectiveAccess from './agents/types/effective-access/route';
import * as authSession from './auth/session/route';
import * as pricingOverride from './catalog/pricing/[provider]/[modelId]/override/route';
import * as providerModel from './catalog/provider-models/[provider]/[modelId]/route';
import * as virtualModels from './catalog/virtual-models/route';
import * as virtualModel from './catalog/virtual-models/[id]/route';
import * as simulate from './policy/evaluate/simulate/route';
import * as grants from './policy/grants/route';
import * as roles from './policy/roles/route';
import * as bundles from './skills/bundles/route';
import * as bundle from './skills/bundles/[slug]/route';
import * as sources from './trigger-sources/route';
import * as source from './trigger-sources/[id]/route';
import * as triggers from './triggers/route';
import * as trigger from './triggers/[id]/route';
import * as fire from './triggers/[id]/fire/route';
import * as preview from './triggers/schedule-preview/route';

type Handler = (req: NextRequest, context: unknown) => Promise<Response>;

const route = (name: string, handler: unknown) => ({ name, handler: handler as Handler });

/** Routes whose body is required. */
const required = [
  route('POST agents/environments', environments.POST),
  route('POST connections', connections.POST),
  route('PATCH connections/[name]', connection.PATCH),
  route('POST mcp-servers', mcpServers.POST),
  route('PATCH mcp-servers/[name]', mcpServer.PATCH),
  route('POST mcp-servers/test', mcpTest.POST),
  route('POST oauth-clients', oauthClients.POST),
  route('PATCH oauth-clients/[name]', oauthClient.PATCH),
  route('PUT agents/environments/[id]', environment.PUT),
  route('POST agents/runs/[runId]/messages', messages.POST),
  route('POST agents/types', agentTypes.POST),
  route('PATCH agents/types/[typeId]', agentType.PATCH),
  route('POST agents/types/drafts', drafts.POST),
  route('PATCH agents/types/drafts/[id]', draft.PATCH),
  route('POST agents/types/effective-access', effectiveAccess.POST),
  route('PUT catalog/pricing override', pricingOverride.PUT),
  route('PUT catalog/provider-models', providerModel.PUT),
  route('POST catalog/virtual-models', virtualModels.POST),
  route('PUT catalog/virtual-models/[id]', virtualModel.PUT),
  route('POST policy/evaluate/simulate', simulate.POST),
  route('POST policy/grants', grants.POST),
  route('PUT policy/roles', roles.PUT),
  route('POST skills/bundles', bundles.POST),
  route('PATCH skills/bundles/[slug]', bundle.PATCH),
  route('POST trigger-sources', sources.POST),
  route('PATCH trigger-sources/[id]', source.PATCH),
  route('POST triggers', triggers.POST),
  route('PATCH triggers/[id]', trigger.PATCH),
  route('POST triggers/schedule-preview', preview.POST),
];

/** Routes that take a request without a body. */
const optional = [
  route('POST agents/types/[typeId]/runs', agentRuns.POST),
  route('POST triggers/[id]/fire', fire.POST),
];

const notObjects = ['{"name":', 'null', '[1]', '"text"', '5'];

const context = () => ({
  params: Promise.resolve({
    id: 'a',
    typeId: 'a',
    runId: 'a',
    provider: 'p',
    modelId: 'm',
    slug: 's',
  }),
});

const request = (body: string) =>
  new NextRequest('http://localhost/api/x', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body,
  });

let calls: string[];

beforeEach(() => {
  calls = [];
  server.use(
    http.all('*', ({ request: upstream }) => {
      calls.push(`${upstream.method} ${upstream.url}`);
      return HttpResponse.json({ agent_types: [{ id: 'a', slug: 'a' }], id: 'a' });
    }),
  );
});

async function expectRefused(handler: Handler, body: string) {
  const res = await handler(request(body), context());
  expect(res.status, `body ${body}`).toBe(400);
  expect(await res.json(), `body ${body}`).toMatchObject({ code: 'bad_request' });
  expect(calls, `body ${body}`).toEqual([]);
}

describe.each(required)('$name', ({ handler }) => {
  it.each([...notObjects, ''])('refuses the body %j', async (body) => {
    await expectRefused(handler, body);
  });
});

describe.each(optional)('$name', ({ handler }) => {
  it.each(notObjects)('refuses the body %j', async (body) => {
    await expectRefused(handler, body);
  });

  it('takes an empty body as no input', async () => {
    const res = await handler(request(''), context());
    expect(res.status).toBeLessThan(300);
  });
});

// The sign-in route has its own answer shape.
describe('POST auth/session', () => {
  it.each([...notObjects, ''])('refuses the body %j', async (body) => {
    const res = await (authSession.POST as (req: Request) => Promise<Response>)(request(body));
    expect(res.status).toBe(400);
    expect(await res.json()).toMatchObject({ error: 'bad_request' });
    expect(calls).toEqual([]);
  });
});
