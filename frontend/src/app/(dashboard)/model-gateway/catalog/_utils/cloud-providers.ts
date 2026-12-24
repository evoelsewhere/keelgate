/**
 * The settings, credentials and extra headers of a console provider: what each
 * preset asks for and how it goes on the wire. No request is made here.
 */
import type { ProviderHeader, ProviderStatusWire } from '../../_services/catalog-server';
import type { ProviderPreset } from './providers';

export const DEFAULT_AZURE_API_VERSION = '2024-10-21';

export const MAX_HEADERS = 20;
const MAX_HEADER_NAME = 256;
const MAX_HEADER_VALUE = 1024;

/** Every setting a cloud preset has, as typed. A form shows those of its preset. */
export interface CloudSettings {
  region: string;
  roleArn: string;
  externalId: string;
  projectId: string;
  location: string;
  anthropicLocation: string;
  endpoint: string;
  apiVersion: string;
  anthropicEndpoint: string;
}

/** Every credential a preset can take, as typed. It lives only in form state. */
export interface Credential {
  apiKey: string;
  accessKeyId: string;
  secretAccessKey: string;
  /** The service account key file, as text. */
  serviceAccountKey: string;
}

export const EMPTY_CREDENTIAL: Credential = {
  apiKey: '',
  accessKeyId: '',
  secretAccessKey: '',
  serviceAccountKey: '',
};

export const emptySettings = (): CloudSettings => ({
  region: '',
  roleArn: '',
  externalId: '',
  projectId: '',
  location: '',
  anthropicLocation: '',
  endpoint: '',
  apiVersion: DEFAULT_AZURE_API_VERSION,
  anthropicEndpoint: '',
});

export function settingsOf(p: ProviderStatusWire): CloudSettings {
  return {
    region: p.bedrock?.region ?? '',
    roleArn: p.bedrock?.assume_role_arn ?? '',
    externalId: p.bedrock?.external_id ?? '',
    projectId: p.vertexai?.project_id ?? '',
    location: p.vertexai?.location ?? '',
    anthropicLocation: p.vertexai?.anthropic_location ?? '',
    endpoint: p.azure?.endpoint ?? '',
    apiVersion: p.azure?.api_version ?? DEFAULT_AZURE_API_VERSION,
    anthropicEndpoint: p.azure?.anthropic_endpoint ?? '',
  };
}

/** The presets that take extra headers: those that are endpoints of the compatible type. */
export const takesHeaders = (preset: ProviderPreset): boolean =>
  preset === 'anthropic' || preset === 'openai' || preset === 'compatible';

/** What the person calls the credential of a preset. */
export function credentialNoun(preset: string | undefined): string {
  if (preset === 'bedrock') return 'access key';
  if (preset === 'vertexai') return 'service account key';
  return 'API key';
}

// ── Settings ──────────────────────────────────────────────────────────────────

const REGION = /^[a-z]{2,4}(-[a-z]+)+-[0-9]{1,2}$/;
const LOCATION = /^[a-z0-9-]{1,32}$/;
const PROJECT = /^[a-z][a-z0-9-]{4,28}[a-z0-9]$/;
const ROLE_ARN = /^arn:aws[a-z-]*:iam::[0-9]{12}:role\/[\w+=,.@/-]{1,512}$/;
const EXTERNAL_ID = /^[\w+=,.@:/-]{2,1224}$/;

function endpointProblem(value: string): string | undefined {
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    return 'Enter a full address, such as https://my-resource.openai.azure.com.';
  }
  if (url.protocol !== 'https:') return 'Use an https address.';
  if (url.username || url.password || url.search || url.hash) {
    return 'Remove the user name, query and fragment from the address.';
  }
  return undefined;
}

export type SettingsProblems = Partial<Record<keyof CloudSettings, string>>;

export function settingsProblems(preset: ProviderPreset, s: CloudSettings): SettingsProblems {
  const out: SettingsProblems = {};
  const set = (key: keyof CloudSettings, problem: string | undefined) => {
    if (problem) out[key] = problem;
  };
  const location = (value: string) =>
    LOCATION.test(value)
      ? undefined
      : 'Use lower-case letters, digits and hyphens, such as us-central1.';

  if (preset === 'bedrock') {
    const region = s.region.trim();
    const role = s.roleArn.trim();
    set(
      'region',
      !region
        ? 'Enter the region.'
        : REGION.test(region)
          ? undefined
          : 'Enter a region code, such as us-east-1.',
    );
    if (role && !ROLE_ARN.test(role)) {
      set('roleArn', 'Enter the ARN of a role, such as arn:aws:iam::123456789012:role/name.');
    }
    const external = s.externalId.trim();
    if (external && !EXTERNAL_ID.test(external)) {
      set('externalId', 'Use at least 2 characters: letters, digits and + = , . @ : / - _');
    }
  }
  if (preset === 'vertexai') {
    const project = s.projectId.trim();
    const claude = s.anthropicLocation.trim();
    set('location', !s.location.trim() ? 'Enter the location.' : location(s.location.trim()));
    if (claude) set('anthropicLocation', location(claude));
    if (project && !PROJECT.test(project)) {
      set(
        'projectId',
        'Enter a project id: 6 to 30 lower-case letters, digits and hyphens, starting with a letter.',
      );
    }
  }
  if (preset === 'azure') {
    const endpoint = s.endpoint.trim();
    const claude = s.anthropicEndpoint.trim();
    set('endpoint', !endpoint ? 'Enter the endpoint.' : endpointProblem(endpoint));
    if (claude) set('anthropicEndpoint', endpointProblem(claude));
    if (!s.apiVersion.trim()) set('apiVersion', 'Enter the API version.');
  }
  return out;
}

/** The block of a preset as the API takes it. A present block replaces the stored one in full. */
export function settingsBlock(preset: ProviderPreset, s: CloudSettings) {
  const optional = <K extends string>(key: K, value: string) =>
    value.trim() ? ({ [key]: value.trim() } as Record<K, string>) : {};
  if (preset === 'bedrock') {
    return {
      bedrock: {
        region: s.region.trim(),
        ...optional('assume_role_arn', s.roleArn),
        ...optional('external_id', s.externalId),
      },
    };
  }
  if (preset === 'vertexai') {
    return {
      vertexai: {
        ...optional('project_id', s.projectId),
        location: s.location.trim(),
        ...optional('anthropic_location', s.anthropicLocation),
      },
    };
  }
  if (preset === 'azure') {
    return {
      azure: {
        endpoint: s.endpoint.trim(),
        api_version: s.apiVersion.trim(),
        ...optional('anthropic_endpoint', s.anthropicEndpoint),
      },
    };
  }
  return {};
}

// ── Credentials ───────────────────────────────────────────────────────────────

export interface ServiceAccount {
  projectId: string;
  clientEmail: string;
}

export const WRONG_KEY_FILE =
  'This is not a service account key. Use the JSON key that Google Cloud gives you for a service account.';

/** Reads what a service account key says about itself, or nothing for any other text. */
export function readServiceAccount(text: string): ServiceAccount | null {
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    return null;
  }
  if (typeof value !== 'object' || value === null) return null;
  const key = value as Record<string, unknown>;
  if (key.type !== 'service_account') return null;
  if (typeof key.client_email !== 'string' || !key.client_email) return null;
  if (typeof key.private_key !== 'string' || !key.private_key) return null;
  return {
    projectId: typeof key.project_id === 'string' ? key.project_id : '',
    clientEmail: key.client_email,
  };
}

export type CredentialProblems = Partial<Record<keyof Credential, string>>;

/** What is missing from a credential that has to be there. */
export function credentialProblems(preset: ProviderPreset, c: Credential): CredentialProblems {
  if (preset === 'bedrock') {
    return {
      ...(!c.accessKeyId.trim() && { accessKeyId: 'Enter the access key id.' }),
      ...(!c.secretAccessKey.trim() && { secretAccessKey: 'Enter the secret access key.' }),
    };
  }
  if (preset === 'vertexai') {
    if (!c.serviceAccountKey.trim()) {
      return { serviceAccountKey: 'Choose or paste the service account key.' };
    }
    return readServiceAccount(c.serviceAccountKey) ? {} : { serviceAccountKey: WRONG_KEY_FILE };
  }
  return c.apiKey.trim() ? {} : { apiKey: 'Enter the API key.' };
}

/** The credential of a preset as the API takes it; nothing when none was typed. */
export function credentialBody(preset: ProviderPreset, c: Credential) {
  if (preset === 'bedrock') {
    const id = c.accessKeyId.trim();
    const secret = c.secretAccessKey.trim();
    return id || secret ? { aws_key: { access_key_id: id, secret_access_key: secret } } : {};
  }
  if (preset === 'vertexai') {
    const key = c.serviceAccountKey.trim();
    return key ? { service_account_key: key } : {};
  }
  const key = c.apiKey.trim();
  return key ? { api_key: key } : {};
}

/** Every secret a request body carries, so that an error text can never repeat one. */
export function secretsOf(body: Record<string, unknown> | undefined): string[] {
  if (!body) return [];
  const found: unknown[] = [body.api_key, body.service_account_key];
  const aws = body.aws_key as Record<string, unknown> | undefined;
  found.push(aws?.access_key_id, aws?.secret_access_key);
  if (typeof body.service_account_key === 'string') {
    try {
      const key = JSON.parse(body.service_account_key) as { private_key?: unknown };
      // A refusal may quote one line of the key rather than all of it.
      if (typeof key.private_key === 'string') {
        found.push(...key.private_key.split('\n').filter((line) => line.length > 16));
      }
    } catch {
      // Not JSON: the whole text is already listed.
    }
  }
  return found.filter((v): v is string => typeof v === 'string' && v !== '');
}

// ── Extra headers ─────────────────────────────────────────────────────────────

/** Headers that the platform or the HTTP client owns, as the gateway lists them. */
const RESERVED_HEADERS = [
  'authorization',
  'x-api-key',
  'proxy-authorization',
  'host',
  'content-length',
  'content-type',
  'accept',
  'transfer-encoding',
  'connection',
];
const HEADER_NAME = /^[!#$%&'*+.^_|~0-9A-Za-z-]+$/;

/** The rows that are sent: an empty row is one the person has not filled in. */
export const filledHeaders = (rows: ProviderHeader[]): ProviderHeader[] =>
  rows
    .filter((r) => r.name.trim() || r.value)
    .map((r) => ({ name: r.name.trim(), value: r.value }));

/** What is wrong with each row, in the order of the rows. */
export function headerProblems(rows: ProviderHeader[]): (string | undefined)[] {
  const seen = new Set<string>();
  let count = 0;
  return rows.map(({ name, value }) => {
    const trimmed = name.trim();
    if (!trimmed && !value) return undefined;
    count += 1;
    if (!trimmed) return 'Enter the name of the header.';
    const lower = trimmed.toLowerCase();
    const repeated = seen.has(lower);
    seen.add(lower);
    if (!HEADER_NAME.test(trimmed)) return 'A header name has no spaces or colons.';
    if (trimmed.length > MAX_HEADER_NAME) return 'This header name is too long.';
    if (RESERVED_HEADERS.includes(lower)) {
      return `The gateway sets ${trimmed} itself. Remove this row.`;
    }
    if (repeated) return `${trimmed} is listed twice.`;
    if (value.length > MAX_HEADER_VALUE || /\p{Cc}/u.test(value)) {
      return `Use plain text of at most ${MAX_HEADER_VALUE} characters.`;
    }
    if (count > MAX_HEADERS) return `A provider holds at most ${MAX_HEADERS} headers.`;
    return undefined;
  });
}

export const headersValid = (rows: ProviderHeader[]): boolean =>
  headerProblems(rows).every((p) => p === undefined);
