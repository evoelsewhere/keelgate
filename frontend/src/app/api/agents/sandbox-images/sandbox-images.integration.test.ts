/** The BFF routes of the sandbox images over stubbed upstream calls. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { NextRequest } from 'next/server';
import { ApiError } from '@keelgate/server/api-error';

const mocks = vi.hoisted(() => ({
  listImages: vi.fn(),
  createImage: vi.fn(),
  deleteImage: vi.fn(),
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-token' }),
  isSessionValid: vi.fn(),
}));
vi.mock('@keelgate/server/config', () => ({ config: { keelgateAgentsUrl: 'http://agents' } }));
vi.mock('@keelgate/server/sandbox-images-client', () => mocks);

import { isSessionValid } from '@keelgate/server/session';
import { POST as create } from './route';
import { DELETE as remove } from './[name]/route';

const context = { params: Promise.resolve({ name: 'acme-go' }) };
const request = (method: string, body?: object) =>
  new NextRequest('http://localhost/api/agents/sandbox-images', {
    method,
    ...(body && { body: JSON.stringify(body) }),
  });

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(isSessionValid).mockReturnValue(true);
});

describe('/api/agents/sandbox-images', () => {
  it('refuses a caller with no session', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);
    const res = await create(request('POST', { name: 'a' }));
    expect(res.status).toBe(401);
    expect(mocks.createImage).not.toHaveBeenCalled();
  });

  it('passes on the details a form shows and no others', async () => {
    mocks.deleteImage.mockRejectedValue(
      new ApiError(409, 'image_in_use', 'in use', {
        environments: ['review'],
        internal: 'not for the browser',
      }),
    );
    const res = await remove(request('DELETE'), context);
    expect(res.status).toBe(409);
    expect(await res.json()).toEqual({
      code: 'image_in_use',
      message: 'in use',
      details: { environments: ['review'] },
    });
  });
});
