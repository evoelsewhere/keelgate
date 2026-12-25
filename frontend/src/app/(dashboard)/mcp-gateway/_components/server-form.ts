// What the MCP server form holds, and what it sends to the save and the test.

import { headerRow, type HeaderRow } from '@keelgate/components';
import type { McpServerItem } from '@keelgate/shared/console-items';

/** Said where a server's address can only change in the file that declares it. */
export const FILE_MANAGED =
  'This server cannot be changed from here. Ask a platform admin, or change its address in the file it is declared in.';

/** Only a server added in the console can be changed here. */
export const consoleEditable = (server: { item?: McpServerItem }) =>
  server.item?.managed_by === 'console';

export interface ServerForm {
  displayName: string;
  /** Null until the person types one; the display name gives it until then. */
  name: string | null;
  endpoint: string;
  /** Credential headers. A value is write only. */
  auth: HeaderRow[];
  headers: HeaderRow[];
  /** How often the tools are read again, in minutes. */
  minutes: string;
}

export const newServerForm = (): ServerForm => ({
  displayName: '',
  name: null,
  endpoint: '',
  auth: [],
  headers: [],
  minutes: '',
});

export const formOfServer = (item: McpServerItem): ServerForm => ({
  displayName: item.display_name,
  name: item.name,
  endpoint: item.endpoint,
  auth: (item.auth_headers ?? []).map((h) => headerRow(h.name, h.prefix)),
  headers: (item.headers ?? []).map((h) => headerRow(h.name, '', h.value)),
  minutes: item.reintrospect_interval_seconds
    ? String(Math.round(item.reintrospect_interval_seconds / 60))
    : '',
});

/** The name a server takes from its display name. */
export const nameFrom = (displayName: string) =>
  displayName
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63);

export const serverName = (form: ServerForm) => form.name ?? nameFrom(form.displayName);

/** Where a request to the address goes: its scheme, host and port. */
export function destinationOf(endpoint: string): string {
  try {
    const url = new URL(endpoint.trim());
    const port = url.port || (url.protocol === 'http:' ? '80' : '443');
    return `${url.protocol}//${url.hostname.toLowerCase()}:${port}`;
  } catch {
    return endpoint.trim();
  }
}

/** A `${NAME}` a plugin left for the person to fill. */
export const unfilled = (value: string) => /\$\{[^}]*\}/.exec(value)?.[0];

const filled = (rows: HeaderRow[]) => rows.filter((row) => row.name.trim() || row.value);

/** A stored value stays for a header of the same name while the address goes to the same place. */
export function keepsStored(row: HeaderRow, form: ServerForm, saved?: McpServerItem): boolean {
  return (
    saved !== undefined &&
    destinationOf(form.endpoint) === destinationOf(saved.endpoint) &&
    (saved.auth_headers ?? []).some((h) => h.name.toLowerCase() === row.name.trim().toLowerCase())
  );
}

export function serverProblems(form: ServerForm, saved?: McpServerItem) {
  const auth = filled(form.auth);
  const minutes = form.minutes.trim();
  return {
    name:
      saved || /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/.test(serverName(form))
        ? null
        : 'Use lower case letters, digits and hyphens.',
    endpoint: unfilled(form.endpoint)
      ? `Replace ${unfilled(form.endpoint)} with your own value.`
      : /^https?:\/\/[^/\s]+/i.test(form.endpoint.trim())
        ? null
        : 'Enter an address that starts with https://.',
    auth: auth.some((row) => !row.name.trim())
      ? 'Name each credential header.'
      : auth.some((row) => !row.value && !keepsStored(row, form, saved))
        ? 'Enter the value of each credential header.'
        : null,
    headers: filled(form.headers).some((row) => !row.name.trim() || !row.value)
      ? 'Each header needs a name and a value.'
      : filled(form.headers).some((row) => unfilled(row.value))
        ? 'Replace each ${NAME} with your own value.'
        : null,
    minutes:
      !minutes || (/^\d+$/.test(minutes) && Number(minutes) >= 1 && Number(minutes) <= 1440)
        ? null
        : 'Enter 1 to 1440 minutes.',
  };
}

const authOf = (form: ServerForm) =>
  filled(form.auth).map((row) => ({
    name: row.name.trim(),
    prefix: row.prefix,
    value: row.value.trim(),
  }));

const headersOf = (form: ServerForm) =>
  filled(form.headers).map((row) => ({ name: row.name.trim(), value: row.value }));

const interval = (form: ServerForm) =>
  form.minutes.trim() ? { reintrospect_interval_seconds: Number(form.minutes) * 60 } : {};

export function createBody(form: ServerForm): Record<string, unknown> {
  return {
    name: serverName(form),
    display_name: form.displayName.trim(),
    endpoint: form.endpoint.trim(),
    auth_headers: authOf(form),
    headers: headersOf(form),
    ...interval(form),
  };
}

/** What the API gives a new server that names no interval, and what the form says an empty field means. */
const DEFAULT_INTERVAL_SECONDS = 15 * 60;

/** A PATCH. An empty credential value keeps the stored one of that header. */
export function changeBody(form: ServerForm, version: number): Record<string, unknown> {
  return {
    version,
    display_name: form.displayName.trim(),
    endpoint: form.endpoint.trim(),
    auth_headers: authOf(form),
    headers: headersOf(form),
    // A field left out of a PATCH keeps what is stored, so an emptied one is sent.
    reintrospect_interval_seconds: DEFAULT_INTERVAL_SECONDS,
    ...interval(form),
  };
}

/** Whether what a connection to the server is made of differs from what is saved. */
export function connectionChanged(form: ServerForm, saved: McpServerItem): boolean {
  const shape = (
    auth: { name: string; prefix: string }[],
    headers: { name: string; value: string }[],
  ) =>
    JSON.stringify([
      auth.map((h) => [h.name.toLowerCase(), h.prefix]),
      headers.map((h) => [h.name.toLowerCase(), h.value]),
    ]);
  return (
    form.endpoint.trim() !== saved.endpoint ||
    authOf(form).some((h) => h.value) ||
    shape(authOf(form), headersOf(form)) !== shape(saved.auth_headers ?? [], saved.headers ?? [])
  );
}

export interface TestPlan {
  body: Record<string, unknown>;
  /** The saved server is tested, not what the form holds. */
  saved: boolean;
  /** The form differs from what is tested. */
  leftOut: boolean;
}

/**
 * What "Test connection" sends. Typed values and a stored credential cannot be
 * combined, so an unsaved credential means the saved server is tested.
 */
export function testPlan(form: ServerForm, saved?: McpServerItem): TestPlan {
  const typed = {
    body: {
      endpoint: form.endpoint.trim(),
      auth_headers: authOf(form),
      headers: headersOf(form),
    },
    saved: false,
    leftOut: false,
  };
  if (!saved) return typed;
  const dirty = connectionChanged(form, saved);
  if (dirty && authOf(form).every((h) => h.value)) return typed;
  return { body: { server: saved.name }, saved: true, leftOut: dirty };
}
