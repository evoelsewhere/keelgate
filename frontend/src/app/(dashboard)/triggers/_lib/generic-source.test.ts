import { describe, expect, it } from 'vitest';
import {
  attributionDraftOf,
  attributionFrom,
  attributionHint,
  EMPTY_ATTRIBUTION,
  EMPTY_GENERIC_DRAFT,
  eventIdLocationNote,
  eventIdNote,
  eventIdReuseNote,
  fixedEventType,
  genericConfigFrom,
  genericDraftHint,
  pastesSecret,
  takesEventId,
  verificationMethodOf,
  verificationNote,
  type AttributionDraft,
  type GenericSourceDraft,
} from './generic-source';

const HMAC: GenericSourceDraft = {
  ...EMPTY_GENERIC_DRAFT,
  method: 'hmac_sha256',
  header: ' X-Signature ',
  prefix: 'sha256=',
  encoding: 'base64',
};

describe('genericConfigFrom', () => {
  it('sends the header, prefix and encoding for HMAC only', () => {
    expect(genericConfigFrom(HMAC)).toEqual({
      verification: {
        method: 'hmac_sha256',
        header: 'X-Signature',
        prefix: 'sha256=',
        encoding: 'base64',
      },
    });
    expect(genericConfigFrom({ ...HMAC, method: 'bearer' })).toEqual({
      verification: { method: 'bearer' },
    });
  });

  it('sends the token header and prefix, and neither when both are empty', () => {
    const bearer = { ...EMPTY_GENERIC_DRAFT, method: 'bearer' as const };
    expect(genericConfigFrom(bearer)).toEqual({ verification: { method: 'bearer' } });
    expect(
      genericConfigFrom({ ...bearer, tokenHeader: ' X-Api-Key ', tokenPrefix: 'Token ' }),
    ).toEqual({ verification: { method: 'bearer', header: 'X-Api-Key', prefix: 'Token ' } });
  });

  it('sends the user name for basic auth, and nothing of the other methods', () => {
    expect(genericConfigFrom({ ...HMAC, method: 'basic', username: ' azure-devops ' })).toEqual({
      verification: { method: 'basic', username: 'azure-devops' },
    });
  });

  it('sends the signed timestamp only when it is switched on', () => {
    const timestamp = {
      timestampHeader: ' X-Grafana-Timestamp ',
      signedText: '{timestamp}:{body}',
    };
    expect(genericConfigFrom({ ...HMAC, ...timestamp })).not.toHaveProperty(
      'verification.timestamp',
    );
    expect(genericConfigFrom({ ...HMAC, ...timestamp, signsTimestamp: true })).toHaveProperty(
      'verification.timestamp',
      { header: 'X-Grafana-Timestamp', signed_text: '{timestamp}:{body}' },
    );
  });

  it('omits an empty prefix and sends the event type location', () => {
    expect(
      genericConfigFrom({ ...HMAC, prefix: '', eventLocation: 'path', eventKey: ' data.type ' }),
    ).toEqual({
      verification: { method: 'hmac_sha256', header: 'X-Signature', encoding: 'base64' },
      event_type: { path: 'data.type' },
    });
  });

  it('sends where the id of an event sits, and nothing when it is not set', () => {
    expect(
      genericConfigFrom({ ...HMAC, method: 'bearer', eventIdLocation: 'path', eventIdKey: ' id ' }),
    ).toEqual({ verification: { method: 'bearer' }, event_id: { path: 'id' } });
    expect(
      genericConfigFrom({ ...HMAC, eventIdLocation: 'header', eventIdKey: 'X-Webhook-Id' }),
    ).toEqual({
      verification: {
        method: 'hmac_sha256',
        header: 'X-Signature',
        prefix: 'sha256=',
        encoding: 'base64',
      },
      event_id: { header: 'X-Webhook-Id' },
    });
    expect(genericConfigFrom(HMAC)).not.toHaveProperty('event_id');
    // The API refuses an event id beside Standard Webhooks, whose webhook-id is signed.
    expect(
      genericConfigFrom({
        ...HMAC,
        method: 'standard_webhooks',
        eventIdLocation: 'path',
        eventIdKey: 'id',
      }),
    ).not.toHaveProperty('event_id');
  });
});

describe('the event id setting', () => {
  it('is offered for bearer and HMAC, never before a method is chosen, and never for Standard Webhooks', () => {
    expect(takesEventId('bearer')).toBe(true);
    expect(takesEventId('hmac_sha256')).toBe(true);
    expect(takesEventId('')).toBe(false);
    expect(takesEventId('standard_webhooks')).toBe(false);
  });

  it('says what an id buys, and what its absence costs under each method', () => {
    const note = (method: 'bearer' | 'hmac_sha256', signsTimestamp = false) =>
      eventIdNote({ method, signsTimestamp });
    expect(note('bearer')).toMatch(/a repeat of the first, not a second event/);
    expect(note('bearer')).toMatch(/thirty seconds/);
    expect(note('hmac_sha256')).toMatch(/word for word starts nothing/);
    // A signed time ends the replay of a request by itself.
    expect(note('hmac_sha256', true)).toMatch(/eleven minutes.*is a new event/);
  });

  it('suggests a field of the body over a header where the body is signed', () => {
    expect(eventIdLocationNote('path', 'hmac_sha256')).toMatch(/covered by the signature/);
    expect(eventIdLocationNote('header', 'hmac_sha256')).toMatch(/not covered by the signature/);
    expect(eventIdLocationNote('none', 'hmac_sha256')).toBeUndefined();
  });

  it('says what a header costs under HMAC, where the signature is over the body alone', () => {
    expect(eventIdLocationNote('header', 'hmac_sha256')).toMatch(
      /counts as the same event for a day/,
    );
    expect(eventIdLocationNote('path', 'hmac_sha256')).toMatch(/under two ids is two events/);
  });

  it('says that an id names one event for the life of the source, once one is chosen', () => {
    expect(eventIdReuseNote('path')).toMatch(/an id of its own, for the life of this source/);
    expect(eventIdReuseNote('header')).toMatch(/a repeat of the event that first carried it/);
    expect(eventIdReuseNote('none')).toBeUndefined();
  });

  it('says what happens to a repeat that carries something else', () => {
    // It used to be dropped and called a redelivery.
    expect(eventIdReuseNote('path')).toMatch(
      /A repeat that carries something else is kept, and can be replayed/,
    );
    expect(eventIdReuseNote('header')).toMatch(/is kept, and can be replayed/);
  });

  it('says nothing about a signature where there is none', () => {
    expect(eventIdLocationNote('path', 'bearer')).toBeUndefined();
    expect(eventIdLocationNote('header', 'bearer')).toBeUndefined();
  });

  it.each<[string, Partial<GenericSourceDraft>]>([
    ['Name a valid HTTP header for the event id.', { eventIdLocation: 'header', eventIdKey: '' }],
    [
      'The event id header cannot be a credential or signature header.',
      { eventIdLocation: 'header', eventIdKey: 'x-signature' },
    ],
    [
      'Name the event id field as a dotted path, such as id or event.id.',
      { eventIdLocation: 'path', eventIdKey: 'event..id' },
    ],
    [
      'Standard Webhooks names each event by its signed webhook-id, so it takes no event id.',
      { method: 'standard_webhooks', eventIdLocation: 'path', eventIdKey: 'id' },
    ],
  ])('refuses: %s', (hint, patch) => {
    expect(genericDraftHint({ ...HMAC, ...patch }, '')).toBe(hint);
  });

  it('accepts a field of the body and a header that is free', () => {
    expect(
      genericDraftHint({ ...HMAC, eventIdLocation: 'path', eventIdKey: 'event.id' }, ''),
    ).toBeUndefined();
    expect(
      genericDraftHint(
        { ...HMAC, method: 'bearer', eventIdLocation: 'header', eventIdKey: 'X-Webhook-Id' },
        '',
      ),
    ).toBeUndefined();
  });
});

describe('genericDraftHint', () => {
  it('asks for a method, then a valid header', () => {
    expect(genericDraftHint(EMPTY_GENERIC_DRAFT, '')).toBe('Choose how deliveries are verified.');
    expect(genericDraftHint({ ...HMAC, header: 'X Sig' }, '')).toBe(
      'The signature header must be a valid HTTP header name.',
    );
    expect(genericDraftHint(HMAC, '')).toBeUndefined();
  });

  it('refuses a prefix over 32 bytes', () => {
    expect(genericDraftHint({ ...HMAC, prefix: 'x'.repeat(33) }, '')).toBe(
      'The signature prefix can be at most 32 bytes.',
    );
  });

  it('asks for a pasted secret, and never for a bearer one', () => {
    const paste = { ...HMAC, secretChoice: 'paste' as const };
    expect(genericDraftHint(paste, ' ')).toBe("Paste the sender's signing secret.");
    expect(genericDraftHint(paste, 's')).toBeUndefined();
    expect(pastesSecret({ ...paste, method: 'bearer' })).toBe(false);
  });

  it('refuses a credential or signature header as the event type header', () => {
    const hint = 'The event type header cannot be a credential or signature header.';
    const at = (eventKey: string, draft = HMAC) =>
      genericDraftHint({ ...draft, eventLocation: 'header', eventKey }, '');
    expect(at('authorization')).toBe(hint);
    expect(at('Webhook-Signature')).toBe(hint);
    expect(at('WEBHOOK-ID', { ...HMAC, method: 'standard_webhooks' })).toBe(hint);
    expect(at('x-signature')).toBe(hint);
    expect(at('X-Signature', { ...HMAC, method: 'bearer' })).toBeUndefined();
    expect(at('X-Event-Key')).toBeUndefined();
  });

  it('checks the event type header and path', () => {
    expect(genericDraftHint({ ...HMAC, eventLocation: 'header', eventKey: '' }, '')).toBe(
      'Name a valid HTTP header for the event type.',
    );
    expect(genericDraftHint({ ...HMAC, eventLocation: 'path', eventKey: 'a.' }, '')).toMatch(
      /dotted path/,
    );
    expect(
      genericDraftHint({ ...HMAC, eventLocation: 'path', eventKey: 'data.type' }, ''),
    ).toBeUndefined();
  });
});

describe('reading a stored source', () => {
  it('reads the method of a generic source only', () => {
    const config = { verification: { method: 'standard_webhooks' } };
    expect(verificationMethodOf('generic', config)).toBe('standard_webhooks');
    expect(verificationMethodOf('github', config)).toBeUndefined();
    expect(verificationMethodOf('generic', { verification: { method: 'rsa' } })).toBeUndefined();
  });

  it('fixes the event type webhook when the source has no event type location', () => {
    expect(fixedEventType('generic', { verification: { method: 'bearer' } })).toBe('webhook');
    expect(fixedEventType('generic', { event_type: { header: 'X-Event' } })).toBeUndefined();
    expect(fixedEventType('github', undefined)).toBeUndefined();
  });
});

describe('attribution', () => {
  const FULL: AttributionDraft = {
    links: [{ label: ' #{{ data.number }} ', url: 'https://t.example.com/{{data.id}}' }],
    actor: { name: 'Tracker', kind: 'system', url: '' },
    object: { label: '{{ data.title }}', url: 'https://t.example.com/{{ data.id }}' },
    verbs: [{ eventType: 'issue.created', verb: 'created' }],
  };

  it('writes the block into the config on create, trimmed', () => {
    expect(genericConfigFrom({ ...HMAC, method: 'bearer', attribution: FULL })).toEqual({
      verification: { method: 'bearer' },
      attribution: {
        links: [{ label: '#{{ data.number }}', url: 'https://t.example.com/{{data.id}}' }],
        actor: { name: 'Tracker', kind: 'system' },
        object: { label: '{{ data.title }}', url: 'https://t.example.com/{{ data.id }}' },
        verbs: { 'issue.created': 'created' },
      },
    });
  });

  it('omits an empty block', () => {
    expect(genericConfigFrom({ ...HMAC, method: 'bearer' })).not.toHaveProperty('attribution');
    expect(attributionFrom(EMPTY_ATTRIBUTION)).toEqual({});
  });

  it('reads a stored block back into the form', () => {
    const config = { attribution: attributionFrom(FULL) };
    expect(attributionFrom(attributionDraftOf(config))).toEqual(attributionFrom(FULL));
    expect(attributionDraftOf({ verification: {} })).toEqual(EMPTY_ATTRIBUTION);
  });

  it('accepts a complete block, and blocks the wizard on a broken one', () => {
    expect(attributionHint(FULL)).toBeUndefined();
    expect(attributionHint(EMPTY_ATTRIBUTION)).toBeUndefined();
    const broken = { ...FULL, actor: { ...FULL.actor, kind: '' as const } };
    expect(genericDraftHint({ ...HMAC, attribution: broken }, '')).toBe(
      'Choose what kind of actor it is.',
    );
  });

  it.each<[string, Partial<AttributionDraft>]>([
    [
      'A source can have at most 10 links.',
      { links: Array.from({ length: 11 }, () => ({ label: 'a', url: 'https://x' })) },
    ],
    ['Give every link a label and a URL.', { links: [{ label: 'a', url: ' ' }] }],
    ['Name the actor, or clear its URL.', { actor: { name: '', kind: '', url: 'https://x' } }],
    ['Name the actor, or clear its kind.', { actor: { name: '', kind: 'bot', url: '' } }],
    ['Label the object, or clear its URL.', { object: { label: '', url: 'https://x' } }],
    ['Set the actor name and the object label together.', { object: { label: '', url: '' } }],
    ['Give every verb an event type and a verb.', { verbs: [{ eventType: 'a', verb: '' }] }],
    [
      'Map each event type to one verb.',
      {
        verbs: [
          { eventType: 'a', verb: 'x' },
          { eventType: ' a', verb: 'y' },
        ],
      },
    ],
    [
      'Write each placeholder as a dotted payload path, such as {{ data.id }}.',
      { links: [{ label: '{{ data..id }}', url: 'https://x' }] },
    ],
    [
      'Write each placeholder as a dotted payload path, such as {{ data.id }}.',
      { object: { label: '{{ data title }}', url: '' } },
    ],
    [
      'A URL template can be at most 2,048 bytes.',
      { links: [{ label: 'a', url: 'https://x/' + 'é'.repeat(1100) }] },
    ],
    [
      'A label, name or verb can be at most 300 characters.',
      { actor: { name: 'n'.repeat(301), kind: 'bot', url: '' } },
    ],
  ])('refuses: %s', (hint, patch) => {
    expect(attributionHint({ ...FULL, ...patch })).toBe(hint);
  });
});

describe('the fields of each verification method', () => {
  const draft = (patch: Partial<GenericSourceDraft>): GenericSourceDraft => ({
    ...EMPTY_GENERIC_DRAFT,
    ...patch,
  });
  const signed = (patch: Partial<GenericSourceDraft>) =>
    draft({
      method: 'hmac_sha256',
      header: 'X-Sig',
      signsTimestamp: true,
      timestampHeader: 'X-Time',
      ...patch,
    });

  it.each([
    draft({ method: 'bearer' }),
    draft({ method: 'bearer', tokenHeader: 'X-Api-Key', tokenPrefix: 'Token ' }),
    draft({ method: 'basic', username: 'azure-devops' }),
    signed({}),
    signed({ signedText: '{timestamp}{body}' }),
  ])('takes a complete draft', (complete) => {
    expect(genericDraftHint(complete, '')).toBeUndefined();
  });

  it.each([
    ['The token header must be a valid HTTP header name.', { tokenHeader: 'X Key' }],
    ['The token prefix can be at most 32 bytes.', { tokenPrefix: 'x'.repeat(33) }],
    [
      'The event type header cannot be a credential or signature header.',
      { tokenHeader: 'X-Api-Key', eventLocation: 'header' as const, eventKey: 'x-api-key' },
    ],
  ])('refuses on a token: %s', (hint, patch) => {
    expect(genericDraftHint(draft({ method: 'bearer', ...patch }), '')).toBe(hint);
  });

  it.each([
    ['Choose the user name your sender uses.', ' '],
    ['The user name cannot hold a colon.', 'a:b'],
    ['The user name can be at most 128 bytes.', 'é'.repeat(65)],
  ])('refuses on basic auth: %s', (hint, username) => {
    expect(genericDraftHint(draft({ method: 'basic', username }), '')).toBe(hint);
  });

  it.each([
    ['Name the header that carries the timestamp.', { timestampHeader: '' }],
    ['The timestamp and the signature need a header each.', { timestampHeader: 'x-sig' }],
    ['Write {timestamp} and {body} once each in the signed text.', { signedText: '{body}' }],
    [
      'Write {timestamp} and {body} once each in the signed text.',
      { signedText: '{timestamp}{body}{body}' },
    ],
    [
      'The signed text can be at most 64 bytes.',
      { signedText: '{timestamp}{body}' + '.'.repeat(64) },
    ],
  ])('refuses on a signed timestamp: %s', (hint, patch) => {
    expect(genericDraftHint(signed(patch), '')).toBe(hint);
  });

  it('describes a stored source by the header or the name it uses', () => {
    const note = (verification: Record<string, unknown>) =>
      verificationNote(verification.method as never, { verification });
    expect(note({ method: 'bearer' })).toMatch(/the bearer token in the Authorization header/);
    expect(note({ method: 'bearer', header: 'X-Api-Key' })).toMatch(/the X-Api-Key header/);
    expect(note({ method: 'basic', username: 'azure-devops' })).toMatch(/user name azure-devops/);
    expect(note({ method: 'hmac_sha256', timestamp: { header: 'X-T' } })).toMatch(
      /more than five minutes old/,
    );
  });
});
