import { eventSummary } from '../_types';
import { describe, expect, it } from 'vitest';
import type { KeelgateEvent } from '../_types';
import { eventSentence, fieldName, fieldWords, typeOptions } from './event-words';

describe('fieldWords', () => {
  it.each([
    ['budget', { limit_usd: 60, reset_cadence: 'monthly' }, {}, '$60.00 a month'],
    ['budget', { limit_usd: 5, reset_cadence: 'weekly' }, {}, '$5.00 a week'],
    ['budget', null, {}, 'No budget'],
    ['limit_usd', 5000, { reset_cadence: 'monthly' }, '$5,000.00 a month'],
    ['delegation_required', false, {}, 'Off'],
    ['enabled', true, {}, 'On'],
    ['name', 'Code review', {}, 'Code review'],
    ['scopes', ['a:read', 'b:write'], {}, ['a:read', 'b:write']],
    ['hosts', [], {}, 'None'],
    ['state', 'budget_exhausted', {}, 'Budget exhausted'],
  ])('writes %s %o in words', (field, value, entity, words) => {
    expect(fieldWords(field, value, entity)).toEqual(words);
  });

  it('writes a field name as words', () => {
    expect(fieldName('delegation_required')).toBe('Delegation required');
  });
});

describe('eventSentence', () => {
  const event = (type: string, subject: string) =>
    ({
      type,
      subject,
      data: { entity: {} },
      keelgateprincipal: 'usr_1',
      keelgateprincipalname: 'Dev Operator',
    }) as unknown as KeelgateEvent;

  it('says who did what to a thing', () => {
    expect(eventSentence(event('policy.grant.updated.v1', 'grants/grt_7f3a91c4'))).toBe(
      'Dev Operator updated grant grt_7f3a91c4',
    );
  });

  it('says only by whom when the title has said what happened', () => {
    expect(eventSentence(event('agents.run.completed.v1', 'runs/abc'))).toBe('By Dev Operator');
  });
});

describe('eventSummary', () => {
  it.each([
    ['agents.integration.created.v1', 'Integration created: x'],
    ['agents.connection.updated.v1', 'Connection updated: x'],
    ['agents.mcp_server.deleted.v1', 'MCP server deleted: x'],
    ['agents.oauth_client.created.v1', 'OAuth client created: x'],
    ['inference.provider.created.v1', 'Model provider created: x'],
    ['platform.sandbox_service.created.v1', 'Sandbox service created: x'],
    ['skills.bundle.created.v1', 'Bundle created: x'],
  ])('names what %s is about', (type, words) => {
    const event = { type, subject: '', data: { entity: { name: 'x' } } };
    expect(eventSummary(event as unknown as KeelgateEvent)).toBe(words);
  });
});

describe('typeOptions', () => {
  it('lists types by their words, sorted, and tells two of the same words apart', () => {
    expect(
      typeOptions([
        'skills.bundle.created.v1',
        'agents.run.completed.v1',
        'x.a.done.v1',
        'x.b.done.v1',
      ]),
    ).toMatchObject([
      { value: 'skills.bundle.created.v1', label: 'Bundle created' },
      { value: 'x.a.done.v1', label: 'Resource done (x.a.done.v1)' },
      { value: 'x.b.done.v1', label: 'Resource done (x.b.done.v1)' },
      { value: 'agents.run.completed.v1', label: 'Run completed' },
    ]);
  });
});

describe('catalog events', () => {
  const summary = (type: string, entity: Record<string, unknown>) =>
    eventSummary({ type, subject: '', data: { entity } } as unknown as KeelgateEvent);

  it('says what was done to a plugin', () => {
    const entity = { name: 'review', programs: [{ accepted: true }, { accepted: false }] };

    expect(summary('skills.plugin.updated.v1', entity)).toBe(
      'Plugin review: 1 program accepted, 1 acceptance taken back',
    );
  });

  it('says what the organization saved for its agents', () => {
    expect(summary('agents.defaults.updated.v1', { repository_content: false })).toBe(
      'Agent defaults saved: use what the repository brings is off',
    );
  });

  it('reads the plugins of a bundle by name', () => {
    expect(fieldWords('plugins', [{ source: 'official', name: 'review' }], {})).toEqual(['review']);
  });
});
