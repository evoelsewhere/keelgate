/**
 * `?theme=default` draws one page with the default theme. The proxy turns the query into a request
 * header, because a layout sees no query. Both run only for the person who asked.
 */
export const THEME_PARAM = 'theme';
export const THEME_OVERRIDE_HEADER = 'x-theme-override';

export function wantsDefaultTheme(query: URLSearchParams): boolean {
  return query.get(THEME_PARAM) === 'default';
}
