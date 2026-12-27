import { describe, expect, it } from 'vitest';
import {
  NO_FILTERS,
  deliveryIdOf,
  eventPeople,
  eventSummary,
  eventTone,
  withoutOutsideIds,
  filterParams,
  principalName,
  resourceOf,
  traceIdOf,
  triggerIdsOf,
} from './index';
import type { KeelgateEvent } from './index';

const event = (over: Partial<KeelgateEvent> = {}): KeelgateEvent => ({
  specversion: '1.0',
  id: 'e1',
  source: 'keelgate-agents',
  type: 'agents.run.failed.v1',
  subject: 'runs/2b4e8c1d-5f7a-4c2e-9b1d-0e6f3a8c7d21',
  time: '2026-11-06T03:14:07Z',
  datacontenttype: 'application/json',
  keelgatetenant: 't',
  keelgateprincipal: 'agent-subject',
  keelgateprincipaltype: 'AGENT',
  keelgatechaindepth: 0,
  data: { entity: { error: 'sandbox_lost' }, occurred_at: '2026-11-06T03:14:07Z' },
  ...over,
});

describe('people on run and delivery events', () => {
  const withPeople = (type: string) =>
    event({
      type,
      data: {
        entity: {
          started_by_user_id: 'usr_1',
          sender_external_id: 'U01',
          message_sender_user_id: 'usr_2',
          message_sender_external_id: 'U02',
        },
        changed: ['state', 'sender_external_id'],
        occurred_at: '2026-11-06T03:14:07Z',
      },
    });

  it('names who started a run or delivery and who sent its message', () => {
    expect(eventPeople(withPeople('agents.run.message_received.v1'))).toEqual([
      { label: 'Started by', userId: 'usr_1' },
      { label: 'From', userId: 'usr_2' },
    ]);
    expect(eventPeople(withPeople('triggers.delivery.failed.v1'))[0]?.userId).toBe('usr_1');
  });

  it('names nobody on any other event', () => {
    expect(eventPeople(withPeople('policy.grant.updated.v1'))).toEqual([]);
  });

  it('leaves the outside ids out of the entity and the changed fields', () => {
    const shown = withoutOutsideIds(withPeople('agents.run.created.v1'));
    expect(shown.data.entity).toEqual({
      started_by_user_id: 'usr_1',
      message_sender_user_id: 'usr_2',
    });
    expect(shown.data.changed).toEqual(['state']);
  });

  it("leaves an account link's outside id out of its entity and subject", () => {
    const shown = withoutOutsideIds(
      event({
        type: 'integrations.link.created.v1',
        subject: 'integration-links/github-example-org/4821',
        data: {
          entity: { integration: 'github-example-org', external_user_id: '4821', user_id: 'u1' },
          occurred_at: '2026-11-06T03:14:07Z',
        },
      }),
    );
    expect(JSON.stringify(shown)).not.toContain('4821');
    expect(shown.subject).toBe('integration-links/github-example-org');
  });
});

describe('filterParams', () => {
  it('sends every category of a tab and repeats each list filter', () => {
    const params = filterParams({
      ...NO_FILTERS,
      tab: 'triggers',
      agents: ['triage', 'pr-reviewer'],
      query: ' sandbox ',
    });
    expect(params.getAll('category')).toEqual([
      'triggers.trigger',
      'triggers.source',
      'triggers.delivery',
      'triggers.feedback',
    ]);
    expect(params.getAll('agent')).toEqual(['triage', 'pr-reviewer']);
    expect(params.get('q')).toBe('sandbox');
  });

  it('sends nothing for no filters', () => {
    expect(filterParams(NO_FILTERS).toString()).toBe('');
  });
});

describe('traceIdOf', () => {
  it('reads a W3C trace id and refuses anything else', () => {
    expect(traceIdOf('00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01')).toBe(
      '4bf92f3577b34da6a3ce929d0e0e4736',
    );
    expect(traceIdOf('00-abc/../x?y-00f067aa0ba902b7-01')).toBeNull();
  });
});

describe('event display', () => {
  it('summarises a failed run with its error', () => {
    expect(eventSummary(event())).toBe('Run failed: sandbox_lost');
  });

  it('says in words that setup results were cleared', () => {
    const cleared = event({
      type: 'agents.environment.setup_cleared.v1',
      data: { entity: { name: 'Go services' }, links: {} },
    } as never);
    expect(eventSummary(cleared)).toBe('Setup results cleared: Go services');
  });

  it('names the side of a tenant switch without the other tenant', () => {
    const e = (direction: string) =>
      event({
        type: 'identity.tenant.switched.v1',
        data: { entity: { session_id: 's', principal_id: 'p', direction }, occurred_at: '' },
      });
    expect(eventSummary(e('in'))).toBe('Switched into this tenant');
    expect(eventSummary(e('out'))).toBe('Switched to another tenant');
  });

  it('lists account link events under Identity and names them', () => {
    expect(filterParams({ ...NO_FILTERS, tab: 'identity' }).getAll('category')).toContain(
      'identity.integration_link',
    );
    const e = event({
      type: 'identity.integration_link.removed.v1',
      data: { entity: { integration: 'github-example-org', method: 'link' }, occurred_at: '' },
    });
    expect(eventSummary(e)).toBe('Account link removed');
  });

  // With no account name in the payload the label is the integration alone.
  it.each([
    [{ integration: 'github-example-org', external_user_id: '4821' }, 'github-example-org'],
    [
      { integration: 'slack-engineering', external_user_id: '4821', external_display_name: 'dana' },
      'slack-engineering/dana',
    ],
  ])('names an account link as %o, never by the outside id', (entity, label) => {
    const e = event({
      type: 'identity.integration_link.created.v1',
      subject: `integration-links/${entity.integration}/4821`,
      data: { entity, occurred_at: '' },
    });
    expect(resourceOf(e)).toEqual({ kind: 'Account link', label });
  });

  it('reads a run sandbox subject as the sandbox', () => {
    const e = event({ subject: 'runs/2b4e8c1d-5f7a-4c2e-9b1d-0e6f3a8c7d21/sandbox' });
    expect(resourceOf(e)).toEqual({ kind: 'Sandbox', label: '2b4e8c1d' });
  });

  it('falls back to the subject when the event has no principal name', () => {
    expect(principalName(event())).toBe('agent-subject');
    expect(principalName(event({ keelgateprincipalname: 'triage' }))).toBe('triage');
  });

  it('collects the chain triggers and the delivery trigger once each', () => {
    const e = event({
      subject: 'deliveries/dlv_1',
      keelgatetriggers: ['trg_a'],
      data: { entity: { trigger_id: 'trg_a' }, occurred_at: '' },
    });
    expect(triggerIdsOf(e)).toEqual(['trg_a']);
    expect(deliveryIdOf(e)).toBe('dlv_1');
  });
});

describe('eventTone', () => {
  it('reads a feedback write as an error, since only a failed one is recorded', () => {
    expect(eventTone('triggers.feedback.write.v1')).toBe('error');
    expect(eventTone('triggers.delivery.failed.v1')).toBe('error');
  });
});

describe('a delivery that a limit held back', () => {
  it.each([
    ['ticket_limit', 'its ticket has reached the ticket limit'],
    ['factory_limit', 'its factory has reached its limit'],
    [undefined, 'a limit was reached'],
  ])('names the limit of the reason %s', (reason, words) => {
    const held = event({
      type: 'triggers.delivery.over_limit.v1',
      data: { entity: { ...(reason && { reason }) }, occurred_at: '2026-12-06T03:14:07Z' },
    });
    expect(eventSummary(held)).toBe(`Delivery started no run: ${words}`);
  });
});

describe('memory events', () => {
  const memory = (verb: string, entity: Record<string, unknown>, changed?: string[]) =>
    event({
      type: `agents.memory.${verb}.v1`,
      subject: 'memories/mem-1',
      data: { entity, occurred_at: '2026-12-06T03:14:07Z', ...(changed && { changed }) },
    });

  it.each([
    ['created', { state: 'proposed' }, undefined, 'Memory proposed by a run'],
    ['created', { state: 'active' }, undefined, 'Memory added'],
    ['updated', { state: 'active' }, ['state', 'expires_at'], 'Memory taken into use'],
    ['updated', { state: 'rejected' }, ['state'], 'Memory rejected'],
    ['updated', { state: 'active' }, ['version', 'trust'], 'Memory edited'],
    ['updated', { state: 'active' }, ['expires_at'], 'Memory kept for longer'],
    [
      'created',
      { state: 'active', repository: 'github.com/o/n' },
      undefined,
      'Memory added: github.com/o/n',
    ],
  ])('says %s %j %j', (verb, entity, changed, words) => {
    expect(eventSummary(memory(verb, entity, changed))).toBe(words);
  });

  it('lists them under Agents and names the resource', () => {
    expect(filterParams({ ...NO_FILTERS, tab: 'agents' }).getAll('category')).toContain(
      'agents.memory',
    );
    expect(resourceOf(memory('created', {}))).toEqual({ kind: 'Memory', label: 'mem-1' });
  });
});
