/**
 * @tier 3 · triggers-scoped. The generic webhook source: the draft the source
 * step collects, the config the API stores, and what the console reads back.
 */

import { FIELD_PATH, placeholderKeys, placeholderPattern } from './field-path';

/** The provider id of a generic webhook source. */
export const GENERIC_PROVIDER = 'generic';

/** The event type of every delivery to a generic source with no event type location. */
export const GENERIC_EVENT_TYPE = 'webhook';

export type VerificationMethod =
  'bearer' | 'basic' | 'hmac_sha256' | 'standard_webhooks' | 'google_id_token';
export type SignatureEncoding = 'hex' | 'base64';
/** Whether the platform generates the secret or the admin pastes the sender's. */
export type SecretChoice = 'generate' | 'paste';
/** Where a setting reads its value from: nowhere, a header, or a field of the body. */
export type FieldLocation = 'none' | 'header' | 'path';
export type EventTypeLocation = FieldLocation;
/** Where the id that names an event is read from. */
export type EventIdLocation = FieldLocation;

export const VERIFICATION_METHODS: {
  value: VerificationMethod;
  title: string;
  description: string;
}[] = [
  {
    value: 'hmac_sha256',
    title: 'HMAC-SHA256',
    description: 'A signature over the raw body, in a header you name.',
  },
  {
    value: 'standard_webhooks',
    title: 'Standard Webhooks',
    description: 'The webhook-id, webhook-timestamp and webhook-signature headers.',
  },
  {
    value: 'bearer',
    title: 'Bearer token',
    description: 'A token in the Authorization header, or in one you name. Always generated.',
  },
  {
    value: 'basic',
    title: 'Basic auth',
    description: 'A user name you choose and a password. The password is always generated.',
  },
  {
    value: 'google_id_token',
    title: 'Google ID token',
    description: 'A token Google signs for a service account, as a Pub/Sub push sends.',
  },
];

/** Whether a source verified this way may say where the id of an event is. Standard Webhooks names each event by its signed webhook-id already, and nothing is offered before a method is chosen. */
export function takesEventId(method: VerificationMethod | ''): boolean {
  return method !== '' && method !== 'standard_webhooks';
}

export type ActorKind = 'person' | 'bot' | 'system';

export const ACTOR_KINDS: { value: ActorKind; label: string }[] = [
  { value: 'person', label: 'Person' },
  { value: 'bot', label: 'Bot' },
  { value: 'system', label: 'System' },
];

/** The `attribution` block of a generic source's config, as the API stores it. */
export type GenericAttribution = {
  links?: { label: string; url: string }[];
  actor?: { name: string; kind: ActorKind; url?: string };
  object?: { label: string; url?: string };
  /** Event type to the verb the run page shows for it. */
  verbs?: Record<string, string>;
};

/** The attribution form's state. Every string but the actor kind is a template. */
export interface AttributionDraft {
  links: { label: string; url: string }[];
  actor: { name: string; kind: ActorKind | ''; url: string };
  object: { label: string; url: string };
  verbs: { eventType: string; verb: string }[];
}

export const EMPTY_ATTRIBUTION: AttributionDraft = {
  links: [],
  actor: { name: '', kind: '', url: '' },
  object: { label: '', url: '' },
  verbs: [],
};

/** The backend keeps at most this many links per source. */
export const MAX_ATTRIBUTION_LINKS = 10;

/** What the source step collects for a new generic source. */
export interface GenericSourceDraft {
  method: VerificationMethod | '';
  /** The signature header, for `hmac_sha256`. */
  header: string;
  prefix: string;
  encoding: SignatureEncoding;
  /** Whether the signature covers a time as well, for `hmac_sha256`. */
  signsTimestamp: boolean;
  timestampHeader: string;
  /** What the signature covers, with `{timestamp}` and `{body}`. */
  signedText: string;
  /** The header and the prefix of the token, for `bearer`. Both empty means `Authorization: Bearer`. */
  tokenHeader: string;
  tokenPrefix: string;
  /** The user name, for `basic`. */
  username: string;
  audience: string;
  serviceAccount: string;
  secretChoice: SecretChoice;
  eventLocation: EventTypeLocation;
  /** The header name or payload path the event type is read from. */
  eventKey: string;
  eventIdLocation: EventIdLocation;
  /** The header name or payload path the id that names an event is read from. */
  eventIdKey: string;
  attribution: AttributionDraft;
}

export const EMPTY_GENERIC_DRAFT: GenericSourceDraft = {
  method: '',
  header: '',
  prefix: '',
  encoding: 'hex',
  signsTimestamp: false,
  timestampHeader: '',
  signedText: '{timestamp}:{body}',
  tokenHeader: '',
  tokenPrefix: '',
  username: '',
  audience: '',
  serviceAccount: '',
  secretChoice: 'generate',
  eventLocation: 'none',
  eventKey: '',
  eventIdLocation: 'none',
  eventIdKey: '',
  attribution: EMPTY_ATTRIBUTION,
};

const SERVICE_ACCOUNT_SUFFIX = '.gserviceaccount.com';

/** An HTTP header name: one RFC 9110 token. */
const HEADER_NAME = /^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/;

/** Headers that carry credentials or signatures; the backend refuses them as the event type header. */
const RESERVED_EVENT_HEADERS = [
  'authorization',
  'webhook-id',
  'webhook-timestamp',
  'webhook-signature',
];

/** Whether `name` may hold the event type: not a reserved header nor the signature header. */
function eventHeaderAllowed(name: string, signatureHeader: string): boolean {
  const lower = name.toLowerCase();
  return !RESERVED_EVENT_HEADERS.includes(lower) && lower !== signatureHeader.trim().toLowerCase();
}

/** The header that carries the draft's credential or signature, which must not become an event type or id. */
function credentialHeader(draft: GenericSourceDraft): string {
  if (draft.method === 'hmac_sha256') return draft.header;
  return draft.method === 'bearer' ? draft.tokenHeader : '';
}

/** The backend refuses a longer prefix, user name or signed text. */
const MAX_PREFIX_BYTES = 32;
const MAX_USERNAME_BYTES = 128;
const MAX_SIGNED_TEXT_BYTES = 64;

const byteLength = (value: string) => new TextEncoder().encode(value).length;

/** Whether the method lets the admin paste a secret the sender issued. */
export function takesPastedSecret(method: VerificationMethod | ''): boolean {
  return method === 'hmac_sha256' || method === 'standard_webhooks';
}

/** Whether the draft sends a pasted secret, rather than asking for a generated one. */
export function pastesSecret(draft: GenericSourceDraft): boolean {
  return takesPastedSecret(draft.method) && draft.secretChoice === 'paste';
}

/** The `verification` block for the draft, with the keys its method takes. */
function verificationFrom(draft: GenericSourceDraft): Record<string, unknown> {
  const { method } = draft;
  switch (method) {
    case 'hmac_sha256':
      return {
        method,
        header: draft.header.trim(),
        ...(draft.prefix !== '' && { prefix: draft.prefix }),
        encoding: draft.encoding,
        ...(draft.signsTimestamp && {
          timestamp: { header: draft.timestampHeader.trim(), signed_text: draft.signedText },
        }),
      };
    case 'bearer':
      return {
        method,
        ...(draft.tokenHeader.trim() !== '' && { header: draft.tokenHeader.trim() }),
        ...(draft.tokenPrefix !== '' && { prefix: draft.tokenPrefix }),
      };
    case 'basic':
      return { method, username: draft.username.trim() };
    case 'google_id_token':
      return {
        method,
        audience: draft.audience.trim(),
        service_account: draft.serviceAccount.trim(),
      };
    default:
      return { method };
  }
}

/** The config the API stores for the draft. */
export function genericConfigFrom(draft: GenericSourceDraft): Record<string, unknown> {
  const verification = verificationFrom(draft);
  const key = draft.eventKey.trim();
  const idKey = draft.eventIdKey.trim();
  const attribution = attributionFrom(draft.attribution);
  return {
    verification,
    ...(draft.eventLocation !== 'none' && { event_type: { [draft.eventLocation]: key } }),
    // Standard Webhooks names each event by its signed webhook-id, so the backend
    // refuses an event id beside it. The step clears the setting when it is chosen.
    ...(draft.eventIdLocation !== 'none' &&
      takesEventId(draft.method) && { event_id: { [draft.eventIdLocation]: idKey } }),
    ...(Object.keys(attribution).length > 0 && { attribution }),
  };
}

/** What the event id setting says for how the draft is verified, under the control. */
export function eventIdNote({
  method,
  signsTimestamp,
}: Pick<GenericSourceDraft, 'method' | 'signsTimestamp'>): string {
  if (method === 'google_id_token')
    return 'The token does not cover the body, so the id alone tells a repeat from a new event.';
  const named =
    'With one, a retry that arrives late is a repeat of the first, not a second event. ';
  const without =
    method === 'bearer' || method === 'basic'
      ? 'Without one, the same body counts as the same event for thirty seconds only, so a sender that retries later starts a second run.'
      : method === 'hmac_sha256' && signsTimestamp
        ? 'Without one, the same body counts as the same event for eleven minutes, so an alert that comes back word for word later is a new event.'
        : 'Without one, the same body counts as the same event for a day, so an alert that comes back word for word starts nothing.';
  return named + without;
}

/** What has to stay true of the field the admin points the setting at. Nothing is said while it is off. */
export function eventIdReuseNote(location: EventIdLocation): string | undefined {
  if (location === 'none') return undefined;
  return 'Give every event an id of its own, for the life of this source. An id already used is recorded as a repeat of the event that first carried it. A repeat that carries something else is kept, and can be replayed.';
}

/** What the chosen event id location says about where the id sits. Only a signed body makes the choice matter. */
export function eventIdLocationNote(
  location: EventIdLocation,
  method: VerificationMethod | '',
): string | undefined {
  if (method !== 'hmac_sha256') return undefined;
  switch (location) {
    case 'path':
      return 'A field of the body is covered by the signature, so the same text under two ids is two events. Use it when the sender offers one.';
    case 'header':
      return 'A header is not covered by the signature, so the body still stands for the event here: the same text under a new id counts as the same event for a day. Prefer a field of the body.';
    case 'none':
      return undefined;
  }
}

/** The attribution block for the draft, trimmed. Empty when nothing is set, which removes it on update. */
export function attributionFrom(draft: AttributionDraft): GenericAttribution {
  const links = draft.links.map((l) => ({ label: l.label.trim(), url: l.url.trim() }));
  const actorName = draft.actor.name.trim();
  const actorUrl = draft.actor.url.trim();
  const objectLabel = draft.object.label.trim();
  const objectUrl = draft.object.url.trim();
  const verbs = draft.verbs.map((v) => [v.eventType.trim(), v.verb.trim()] as const);
  return {
    ...(links.length > 0 && { links }),
    ...(actorName !== '' && {
      actor: {
        name: actorName,
        kind: draft.actor.kind as ActorKind,
        ...(actorUrl !== '' && { url: actorUrl }),
      },
    }),
    ...(objectLabel !== '' && {
      object: { label: objectLabel, ...(objectUrl !== '' && { url: objectUrl }) },
    }),
    ...(verbs.length > 0 && { verbs: Object.fromEntries(verbs) }),
  };
}

const text = (value: unknown): string => (typeof value === 'string' ? value : '');

/** The form state for a stored source's attribution block. */
export function attributionDraftOf(config: Record<string, unknown> | undefined): AttributionDraft {
  const block = objectAt(config, 'attribution');
  if (block === undefined) return EMPTY_ATTRIBUTION;
  const links = Array.isArray(block.links) ? (block.links as Record<string, unknown>[]) : [];
  const actor = objectAt(block, 'actor');
  const object = objectAt(block, 'object');
  const kind = ACTOR_KINDS.find((k) => k.value === actor?.kind)?.value ?? '';
  return {
    links: links.map((l) => ({ label: text(l?.label), url: text(l?.url) })),
    actor: { name: text(actor?.name), kind, url: text(actor?.url) },
    object: { label: text(object?.label), url: text(object?.url) },
    verbs: Object.entries(objectAt(block, 'verbs') ?? {}).map(([eventType, verb]) => ({
      eventType,
      verb: text(verb),
    })),
  };
}

/** The backend's limits on a URL template, in bytes, and on every other string, in runes. */
const MAX_URL_BYTES = 2048;
const MAX_TEXT_RUNES = 300;

/** Whether a template has a malformed path, or a `{{` left over once the placeholders are taken out. */
const badPlaceholder = (t: string) =>
  placeholderKeys(t).some((key) => !FIELD_PATH.test(key)) ||
  t.replace(placeholderPattern(), '').includes('{{');
const urlTooLong = (u: string) => new TextEncoder().encode(u.trim()).length > MAX_URL_BYTES;
export const textTooLong = (t: string) => [...t.trim()].length > MAX_TEXT_RUNES;

/** Whether one template breaks its own rules: the placeholder grammar or its length limit. */
export function templateInvalid(value: string, url: boolean): boolean {
  return badPlaceholder(value) || (url ? urlTooLong(value) : textTooLong(value));
}

/** Why the attribution cannot be saved, or undefined when it can. Mirrors ADR Decision 3. */
export function attributionHint(draft: AttributionDraft): string | undefined {
  const { links, actor, object, verbs } = draft;
  if (links.length > MAX_ATTRIBUTION_LINKS)
    return `A source can have at most ${MAX_ATTRIBUTION_LINKS} links.`;
  if (links.some((l) => !l.label.trim() || !l.url.trim()))
    return 'Give every link a label and a URL.';
  if (actor.url.trim() && !actor.name.trim()) return 'Name the actor, or clear its URL.';
  if (actor.kind !== '' && !actor.name.trim()) return 'Name the actor, or clear its kind.';
  if (object.url.trim() && !object.label.trim()) return 'Label the object, or clear its URL.';
  if (!actor.name.trim() !== !object.label.trim())
    return 'Set the actor name and the object label together.';
  if (actor.name.trim() && actor.kind === '') return 'Choose what kind of actor it is.';
  if (verbs.some((v) => !v.eventType.trim() || !v.verb.trim()))
    return 'Give every verb an event type and a verb.';
  if (new Set(verbs.map((v) => v.eventType.trim())).size < verbs.length)
    return 'Map each event type to one verb.';

  const urls = [...links.map((l) => l.url), actor.url, object.url];
  const texts = [
    ...links.map((l) => l.label),
    actor.name,
    object.label,
    ...verbs.flatMap((v) => [v.eventType, v.verb]),
  ];
  const templates = [...urls, ...links.map((l) => l.label), actor.name, object.label];
  if (templates.some(badPlaceholder))
    return 'Write each placeholder as a dotted payload path, such as {{ data.id }}.';
  if (urls.some(urlTooLong))
    return `A URL template can be at most ${MAX_URL_BYTES.toLocaleString('en')} bytes.`;
  if (texts.some(textTooLong))
    return `A label, name or verb can be at most ${MAX_TEXT_RUNES} characters.`;
  return undefined;
}

/** Why the draft cannot be created yet, or undefined when it can. */
export function genericDraftHint(draft: GenericSourceDraft, secret: string): string | undefined {
  if (draft.method === '') return 'Choose how deliveries are verified.';
  const verification = verificationHint(draft);
  if (verification !== undefined) return verification;
  if (pastesSecret(draft) && !secret.trim()) return "Paste the sender's signing secret.";
  if (draft.eventLocation === 'header') {
    const header = draft.eventKey.trim();
    if (!HEADER_NAME.test(header)) return 'Name a valid HTTP header for the event type.';
    if (!eventHeaderAllowed(header, credentialHeader(draft)))
      return 'The event type header cannot be a credential or signature header.';
  } else if (draft.eventLocation === 'path') {
    if (!FIELD_PATH.test(draft.eventKey.trim()))
      return 'Name the event type field as a dotted path, such as type or data.action.';
  }
  const idHint = eventIdHint(draft);
  if (idHint !== undefined) return idHint;
  return attributionHint(draft.attribution);
}

/** Why the fields of the chosen method cannot be saved, or undefined when they can. */
function verificationHint(draft: GenericSourceDraft): string | undefined {
  switch (draft.method) {
    case 'hmac_sha256':
      if (!draft.header.trim()) return 'Name the header that carries the signature.';
      if (!HEADER_NAME.test(draft.header.trim()))
        return 'The signature header must be a valid HTTP header name.';
      if (byteLength(draft.prefix) > MAX_PREFIX_BYTES)
        return 'The signature prefix can be at most 32 bytes.';
      return draft.signsTimestamp ? timestampHint(draft) : undefined;
    case 'bearer':
      if (draft.tokenHeader.trim() && !HEADER_NAME.test(draft.tokenHeader.trim()))
        return 'The token header must be a valid HTTP header name.';
      if (byteLength(draft.tokenPrefix) > MAX_PREFIX_BYTES)
        return 'The token prefix can be at most 32 bytes.';
      return undefined;
    case 'basic': {
      const username = draft.username.trim();
      if (!username) return 'Choose the user name your sender uses.';
      if (/[:\p{Cc}]/u.test(username)) return 'The user name cannot hold a colon.';
      if (byteLength(username) > MAX_USERNAME_BYTES)
        return 'The user name can be at most 128 bytes.';
      return undefined;
    }
    case 'google_id_token':
      if (!draft.audience.trim()) return 'Give the audience your sender puts in its token.';
      if (!draft.serviceAccount.trim().endsWith(SERVICE_ACCOUNT_SUFFIX))
        return `Name the sender's service account. Its address ends in ${SERVICE_ACCOUNT_SUFFIX}.`;
      return undefined;
    default:
      return undefined;
  }
}

function timestampHint(draft: GenericSourceDraft): string | undefined {
  const header = draft.timestampHeader.trim();
  if (!HEADER_NAME.test(header)) return 'Name the header that carries the timestamp.';
  if (header.toLowerCase() === draft.header.trim().toLowerCase())
    return 'The timestamp and the signature need a header each.';
  const once = (slot: string) => draft.signedText.split(slot).length === 2;
  if (!once('{timestamp}') || !once('{body}'))
    return 'Write {timestamp} and {body} once each in the signed text.';
  if (byteLength(draft.signedText) > MAX_SIGNED_TEXT_BYTES)
    return 'The signed text can be at most 64 bytes.';
  return undefined;
}

/** Why the event id setting cannot be saved, or undefined when it can. */
function eventIdHint(draft: GenericSourceDraft): string | undefined {
  if (draft.eventIdLocation === 'none')
    return draft.method === 'google_id_token' ? 'Say where the id of each event is.' : undefined;
  if (!takesEventId(draft.method))
    return 'Standard Webhooks names each event by its signed webhook-id, so it takes no event id.';
  if (draft.eventIdLocation === 'header') {
    const header = draft.eventIdKey.trim();
    if (!HEADER_NAME.test(header)) return 'Name a valid HTTP header for the event id.';
    if (!eventHeaderAllowed(header, credentialHeader(draft)))
      return 'The event id header cannot be a credential or signature header.';
  } else if (!FIELD_PATH.test(draft.eventIdKey.trim())) {
    return 'Name the event id field as a dotted path, such as id or event.id.';
  }
  return undefined;
}

/** The event type the trigger step starts with for a generic source. */
export function defaultEventType(location: EventTypeLocation): string {
  return location === 'none' ? GENERIC_EVENT_TYPE : '';
}

function objectAt(value: unknown, key: string): Record<string, unknown> | undefined {
  if (typeof value !== 'object' || value === null) return undefined;
  const child = (value as Record<string, unknown>)[key];
  return typeof child === 'object' && child !== null
    ? (child as Record<string, unknown>)
    : undefined;
}

/** A stored generic or alert source's verification method; undefined for any other source. */
export function verificationMethodOf(
  provider: string,
  config: Record<string, unknown> | undefined,
): VerificationMethod | undefined {
  if (provider !== GENERIC_PROVIDER && provider !== 'alert') return undefined;
  const method = objectAt(config, 'verification')?.method;
  return VERIFICATION_METHODS.some((m) => m.value === method)
    ? (method as VerificationMethod)
    : undefined;
}

export function googleTrustOf(
  provider: string,
  config: Record<string, unknown> | undefined,
): { audience: string; serviceAccount: string } | undefined {
  if (verificationMethodOf(provider, config) !== 'google_id_token') return undefined;
  const verification = objectAt(config, 'verification');
  return {
    audience: text(verification?.audience),
    serviceAccount: text(verification?.service_account),
  };
}

export function removedWithSource(provider: string, config: Record<string, unknown> | undefined) {
  return googleTrustOf(provider, config) === undefined
    ? 'its signing secret is removed'
    : 'its trust in the service account ends';
}

/** The event type every delivery carries, for a generic source with no event type location. */
export function fixedEventType(
  provider: string,
  config: Record<string, unknown> | undefined,
): string | undefined {
  if (provider !== GENERIC_PROVIDER) return undefined;
  return objectAt(config, 'event_type') === undefined ? GENERIC_EVENT_TYPE : undefined;
}

const COUNTED =
  'are rejected before any run starts, and are counted on the source rather than recorded as deliveries.';

/** How the drawer describes a generic source's verification. */
export function verificationNote(
  method: VerificationMethod,
  config?: Record<string, unknown>,
): string {
  const verification = objectAt(config, 'verification');
  switch (method) {
    case 'bearer': {
      const header = text(verification?.header) || 'Authorization';
      return `Deliveries are verified by the bearer token in the ${header} header. Requests without it ${COUNTED}`;
    }
    case 'basic':
      return `Deliveries are verified by basic auth, with the user name ${text(verification?.username)} and the secret as the password. Requests without them ${COUNTED}`;
    case 'google_id_token':
      return `Deliveries are verified by a Google ID token of ${text(verification?.service_account)} for the audience ${text(verification?.audience)}. Requests without a valid one ${COUNTED}`;
    case 'standard_webhooks':
      return `Deliveries are verified with a Standard Webhooks signature. Unsigned requests and requests more than five minutes old ${COUNTED}`;
    case 'hmac_sha256':
      return objectAt(verification, 'timestamp') === undefined
        ? `Deliveries are verified with an HMAC-SHA256 signature over the raw body. Unsigned requests ${COUNTED}`
        : `Deliveries are verified with an HMAC-SHA256 signature over a timestamp and the raw body. Unsigned requests and requests more than five minutes old ${COUNTED}`;
  }
}
