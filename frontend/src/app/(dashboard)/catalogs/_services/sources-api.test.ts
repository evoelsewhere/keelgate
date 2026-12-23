import { afterEach, describe, expect, it, vi } from 'vitest';
import { uploadFiles } from './sources-api';

afterEach(() => vi.unstubAllGlobals());

const answer = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

describe('uploadFiles', () => {
  it('renews the session first, then sends each file under its path', async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(answer(200, { data: [] }))
      .mockResolvedValueOnce(answer(201, { data: { id: 'draft-1' } }));
    vi.stubGlobal('fetch', fetch);

    const res = await uploadFiles([{ file: new File(['x'], 'SKILL.md'), path: 'pdf/SKILL.md' }]);

    expect(res.data).toEqual({ id: 'draft-1' });
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([
      '/api/skills/sources',
      '/api/skills/uploads',
    ]);
    const form = fetch.mock.calls[1]![1].body as FormData;
    expect([...form.getAll('files')].map((f) => (f as File).name)).toEqual(['pdf/SKILL.md']);
  });

  it('sends nothing without a session', async () => {
    const fetch = vi.fn().mockResolvedValue(answer(401, { message: 'Sign in again.' }));
    vi.stubGlobal('fetch', fetch);

    const res = await uploadFiles([{ file: new File(['x'], 'a.zip'), path: 'a.zip' }]);

    expect(res.error).toEqual({ status: 401, message: 'Sign in again.' });
    expect(fetch).toHaveBeenCalledTimes(1);
  });
});
