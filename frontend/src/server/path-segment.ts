/**
 * Path segments for the services' APIs: every id the portal puts into a path goes through `segment`.
 */
import 'server-only';

import { ApiError } from '@keelgate/server/api-error';

/**
 * Encodes one URL path segment, refusing empty, '.' and '..' as not found. encodeURIComponent keeps
 * dot segments, and fetch would resolve them out of the route with the user's token.
 */
export function segment(value: string): string {
  if (value === '' || value === '.' || value === '..') {
    throw new ApiError(404, 'not_found', 'Not found.');
  }
  return encodeURIComponent(value);
}
