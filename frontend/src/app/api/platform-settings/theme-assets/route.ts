/**
 * /api/platform-settings/theme-assets: stores a logo, favicon or font for the theme.
 *
 * POST the bytes of one .svg or .woff2 file  201 { data: { url, name, size } }
 *      400 { code: 'invalid_field', message }     the file was refused, and why
 *      409 { code: 'managed_by_file', message }   a theme file is mounted, which wins
 *      409 { code: 'https_required', message }    a theme only names https:// addresses
 *      413 { code: 'payload_too_large', message }
 *      4xx { code, message }                      identity's refusal, passed through
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { ApiError } from '@keelgate/server/api-error';
import { publicOrigin } from '@keelgate/server/public-origin';
import { withAuth } from '@keelgate/server/route-helpers';
import { MAX_FONT_BYTES } from '@keelgate/lib/theme-assets';
import { uploadThemeAsset } from '../../../(dashboard)/settings/platform/_services/settings-server';

/** The body, counted as it arrives: a request may leave out its length. */
async function readFile(req: Request): Promise<Uint8Array<ArrayBuffer>> {
  const chunks: Uint8Array[] = [];
  let size = 0;
  for (const reader = req.body?.getReader(); reader;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > MAX_FONT_BYTES) {
      await reader.cancel();
      throw new ApiError(413, 'payload_too_large', 'The file is larger than 2 MB.');
    }
    chunks.push(value);
  }
  const file = new Uint8Array(size);
  let at = 0;
  for (const chunk of chunks) {
    file.set(chunk, at);
    at += chunk.byteLength;
  }
  return file;
}

export const POST = withAuth(async (req, session) => {
  const file = await readFile(req);
  const data = await uploadThemeAsset(session.accessToken, file, publicOrigin(req));
  return NextResponse.json({ data }, { status: 201 });
});
