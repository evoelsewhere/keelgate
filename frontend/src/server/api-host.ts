import 'server-only';

/**
 * The API host of the install. It is read when a request is served, because the image is built
 * without it.
 */
export function getApiHost(): string | null {
  return process.env.KEELGATE_API_HOST?.trim() || null;
}
