// What the connection form holds, and what it sends.

import { headerRow, type HeaderRow } from '@keelgate/components';
import type { ConnectionConfig, ConnectionItem } from '@keelgate/shared/console-items';

export type ConnectionKind = 'apikey' | 'kubernetes';

export interface ConnectionForm {
  kind: ConnectionKind;
  name: string;
  host: string;
  credential: string;
  headers: HeaderRow[];
  placeholderEnv: string;
  gitUser: string;
  caCert: string;
}

export const newConnectionForm = (): ConnectionForm => ({
  kind: 'apikey',
  name: '',
  host: '',
  credential: '',
  headers: [],
  placeholderEnv: '',
  gitUser: '',
  caCert: '',
});

export const formOfConnection = (item: ConnectionItem): ConnectionForm => ({
  kind: item.adapter === 'kubernetes' ? 'kubernetes' : 'apikey',
  name: item.name,
  host: item.base_host,
  credential: '',
  headers: (item.config?.headers ?? []).map((h) => headerRow(h.name, h.prefix)),
  placeholderEnv: item.config?.placeholder_env ?? '',
  gitUser: item.config?.git_basic_user ?? '',
  caCert: item.ca_cert ?? '',
});

/** The host as the platform stores it. */
export const normalHost = (host: string) => host.trim().toLowerCase();

const NAME = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/;

export function connectionProblems(form: ConnectionForm, needsCredential: boolean) {
  const host = normalHost(form.host);
  return {
    name:
      NAME.test(form.name) && form.name.length <= 63
        ? null
        : 'Use lower case letters, digits and hyphens.',
    host: !host
      ? 'Enter the host.'
      : host.includes('/')
        ? 'Enter a host name only, with no https:// and no path.'
        : null,
    credential: needsCredential && !form.credential.trim() ? 'Enter the credential.' : null,
  };
}

function configOf(form: ConnectionForm): ConnectionConfig {
  const headers = form.headers
    .filter((h) => h.name.trim())
    .map((h) => ({ name: h.name.trim(), ...(h.prefix && { prefix: h.prefix }) }));
  return {
    ...(headers.length > 0 && { headers }),
    ...(form.placeholderEnv.trim() && { placeholder_env: form.placeholderEnv.trim() }),
    ...(form.gitUser.trim() && { git_basic_user: form.gitUser.trim() }),
  };
}

export function createBody(form: ConnectionForm): Record<string, unknown> {
  return {
    name: form.name,
    adapter: form.kind,
    base_host: normalHost(form.host),
    ca_cert: form.caCert.trim(),
    ...(form.kind === 'apikey' && { config: configOf(form) }),
    credential: form.credential.trim(),
  };
}

export function changeBody(form: ConnectionForm, version: number): Record<string, unknown> {
  return {
    version,
    base_host: normalHost(form.host),
    ca_cert: form.caCert.trim(),
    ...(form.kind === 'apikey' && { config: configOf(form) }),
    ...(form.credential.trim() && { credential: form.credential.trim() }),
  };
}
