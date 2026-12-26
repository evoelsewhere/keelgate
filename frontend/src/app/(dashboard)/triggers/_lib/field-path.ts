/**
 * @tier 3 · triggers-scoped. The field path grammar the backend checks for
 * templates, filters and a generic source's event type path. The cases that
 * hold both sides to it are in backend/internal/triggers/testdata/field_paths.json.
 */

import { PATH_PATTERN_SOURCE, TOKEN_PATTERN_SOURCE } from '@keelgate/hades';

/** Dotted segments, e.g. `data.issue.title`, `detail.project-name` or `data."incident.status"`. */
export const FIELD_PATH = new RegExp(`^${PATH_PATTERN_SOURCE}$`);

/** One name that needs no quotes. */
const BARE_SEGMENT = /^[A-Za-z0-9_-]+$/;

/** An object key as a segment of a path, in quotes when it needs them; undefined when no path can name it. */
export function pathSegment(key: string): string | undefined {
  const segment = BARE_SEGMENT.test(key) ? key : `"${key}"`;
  return FIELD_PATH.test(segment) ? segment : undefined;
}

/** The placeholders of a template, as the backend substitutes them. A fresh regex, since `lastIndex` is state. */
export const placeholderPattern = () => new RegExp(TOKEN_PATTERN_SOURCE, 'g');

/** The distinct keys a template's placeholders name. */
export function placeholderKeys(template: string): string[] {
  return [...new Set([...template.matchAll(placeholderPattern())].map((m) => m[1] ?? ''))];
}
