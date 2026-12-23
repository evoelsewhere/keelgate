// What the application (OAuth client) form holds, and what it sends.

import type { OAuthClientItem } from '@keelgate/shared/console-items';

export interface ApplicationForm {
  clientId: string;
  clientName: string;
  /** One redirect address per line. */
  uris: string;
}

export const newApplicationForm = (): ApplicationForm => ({
  clientId: '',
  clientName: '',
  uris: '',
});

export const formOfApplication = (item: OAuthClientItem): ApplicationForm => ({
  clientId: item.client_id,
  clientName: item.client_name,
  uris: item.redirect_uris.join('\n'),
});

export const redirectUris = (text: string) =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);

const LOOPBACK = new Set(['127.0.0.1', 'localhost', '[::1]']);

/** https, or http on a loopback host, with no user and no fragment. */
export function isRedirectUri(raw: string): boolean {
  try {
    const url = new URL(raw);
    if (url.username || url.password || raw.includes('#')) return false;
    return url.protocol === 'https:' || (url.protocol === 'http:' && LOOPBACK.has(url.hostname));
  } catch {
    return false;
  }
}

export function applicationProblems(form: ApplicationForm) {
  const uris = redirectUris(form.uris);
  const bad = uris.find((uri) => !isRedirectUri(uri));
  return {
    clientId: /^[!-~]{1,128}$/.test(form.clientId)
      ? null
      : 'Use up to 128 characters with no space.',
    clientName: form.clientName.trim() ? null : 'Enter the name people will see.',
    uris:
      uris.length === 0
        ? 'Enter at least one redirect address.'
        : bad
          ? `${bad} is not allowed. Use https, or http on 127.0.0.1 or localhost.`
          : null,
  };
}

/** The resource name a client is stored under, taken from its client id. */
export const resourceName = (clientId: string) =>
  clientId
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+/, '')
    .slice(0, 63)
    .replace(/-+$/, '') || 'application';

export const createBody = (form: ApplicationForm): Record<string, unknown> => ({
  name: resourceName(form.clientId),
  client_id: form.clientId,
  client_name: form.clientName.trim(),
  redirect_uris: redirectUris(form.uris),
});

export const changeBody = (form: ApplicationForm, version: number): Record<string, unknown> => ({
  version,
  client_name: form.clientName.trim(),
  redirect_uris: redirectUris(form.uris),
});
