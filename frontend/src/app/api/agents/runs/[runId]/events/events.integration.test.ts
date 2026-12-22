/**
 * Integration tests for GET /api/agents/runs/{runId}/events.
 *
 * MSW stands in for keelgate-agents. The route hands the browser's resume point upstream and
 * passes the stream and the upstream's refusals through.
 */
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { keelgateAgentsUrl: 'http://test-agents' },
}));

vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { GET } from './route';
import { getSession } from '@keelgate/server/session';

const EVENTS_URL = 'http://test-agents/api/v1/runs/run-1/events';

const open = (query = '', headers: Record<string, string> = {}) =>
  GET(new NextRequest(`http://localhost/api/agents/runs/run-1/events${query}`, { headers }), {
    params: Promise.resolve({ runId: 'run-1' }),
  } as never);

/** Answers the upstream stream with one event and returns the headers it was sent. */
function captureUpstream(): () => Headers {
  let seen = new Headers();
  server.use(
    http.get(EVENTS_URL, ({ request }) => {
      seen = request.headers;
      return new HttpResponse(': open\n\nid: 8\nevent: tool_use\ndata: {}\n\n', {
        headers: { 'Content-Type': 'text/event-stream' },
      });
    }),
  );
  return () => seen;
}

beforeEach(() => {
  vi.mocked(getSession).mockResolvedValue({ accessToken: 'test-access-token' } as never);
});

describe('GET /api/agents/runs/{runId}/events', () => {
  it('resumes after Last-Event-ID with the session token and passes the stream through', async () => {
    const sent = captureUpstream();

    const res = await open('', { 'Last-Event-ID': '7' });

    expect(res.status).toBe(200);
    expect(res.headers.get('content-type')).toBe('text/event-stream');
    expect(await res.text()).toContain('id: 8');
    expect(sent().get('last-event-id')).toBe('7');
    expect(sent().get('authorization')).toBe('Bearer test-access-token');
  });

  it('takes `after` as the resume point of a stream the page opens itself', async () => {
    const sent = captureUpstream();

    await open('?after=5');

    expect(sent().get('last-event-id')).toBe('5');
  });

  it('passes the upstream refusal through', async () => {
    server.use(
      http.get(EVENTS_URL, () =>
        HttpResponse.json(
          { code: 'resource_not_found', message: 'run not found' },
          { status: 404 },
        ),
      ),
    );

    const res = await open();

    expect(res.status).toBe(404);
    expect(await res.json()).toEqual({ code: 'resource_not_found', message: 'run not found' });
  });
});
