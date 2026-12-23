/**
 * /theme-assets/{name}: a logo, favicon or font that was uploaded for the theme.
 *
 * GET 200 the file, kept by the browser for good: its name is the hash of its bytes
 *     404 no such file
 *     502 identity did not answer
 *
 * It needs no session, as the sign-in page shows the logo. src/proxy.ts leaves the path out.
 */
import 'server-only';

import { ThemeAssetError, readThemeAsset } from '@keelgate/server/theme/assets';
import { themeAssetType } from '@keelgate/lib/theme-assets';

const refused = (status: number) =>
  new Response(null, { status, headers: { 'Cache-Control': 'no-store' } });

export async function GET(
  _request: Request,
  { params }: { params: Promise<{ name: string }> },
): Promise<Response> {
  const { name } = await params;
  const type = themeAssetType(name);
  if (!type) return refused(404);
  let content: ArrayBuffer;
  try {
    content = await readThemeAsset(name);
  } catch (err) {
    return refused(err instanceof ThemeAssetError && err.status === 404 ? 404 : 502);
  }
  return new Response(content, {
    headers: {
      'Content-Type': type,
      'Cache-Control': 'public, max-age=31536000, immutable',
      'X-Content-Type-Options': 'nosniff',
      // For a person who opens an SVG by its address: nothing runs, loads or is sent from it.
      'Content-Security-Policy':
        "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox",
      // A font is always a cross-origin request, and nothing here is private.
      'Access-Control-Allow-Origin': '*',
    },
  });
}
