/** The BFF route of the tenant's agent defaults over a mocked keelgate-agents. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { NextRequest } from 'next/server';

const client = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-token' }),
  isSessionValid: vi.fn().mockReturnValue(true),
}));
vi.mock('@keelgate/server/agents-client', () => ({ agentsClient: () => client }));
import { GET, PUT } from './route';

const URL_ = 'http://localhost/api/agent-defaults';
const put = (body: string) => new NextRequest(URL_, { method: 'PUT', body });

beforeEach(() => {
  client.get.mockReset().mockResolvedValue({ repository_content: true });
  client.put.mockReset().mockResolvedValue({ repository_content: false });
});

describe('/api/agent-defaults', () => {
  it('reads and writes the defaults', async () => {
    const read = await GET(new NextRequest(URL_));
    const written = await PUT(put('{"repository_content":false,"extra":1}'));

    expect(await read.json()).toEqual({ data: { repository_content: true } });
    expect(await written.json()).toEqual({ data: { repository_content: false } });
    expect(client.put).toHaveBeenCalledWith('/api/v1/agent-defaults', {
      repository_content: false,
    });
  });

  it('writes the prefix of stage labels alone', async () => {
    await PUT(put('{"stage_label_prefix":"stage:"}'));
    expect(client.put).toHaveBeenCalledWith('/api/v1/agent-defaults', {
      stage_label_prefix: 'stage:',
    });
  });

  it.each(['{}', '{"repository_content":"no"}'])('refuses %s', async (body) => {
    expect((await PUT(put(body))).status).toBe(400);
    expect(client.put).not.toHaveBeenCalled();
  });
});
