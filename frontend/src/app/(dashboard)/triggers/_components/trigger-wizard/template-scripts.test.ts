import { runInNewContext } from 'node:vm';
import { describe, expect, it, vi } from 'vitest';
import { sourceTemplate } from './source-templates';

const ADDRESS = 'https://api.example.com/api/v1/webhooks/src-1';

/** The business rule of the ServiceNow template, on stand-ins for the objects of ServiceNow. */
function runRule(
  table: string,
  answers: (number | Error)[],
  properties: Record<string, string> = {},
  sleep: ((ms: number) => void) | undefined = vi.fn(),
) {
  const script = sourceTemplate('servicenow')
    .steps.flatMap((s) => s.copy ?? [])
    .find((c) => c.label === 'Script')!.text;
  const all: Record<string, string> = {
    'agents.address': ADDRESS,
    'agents.token': 'the-token',
    'glide.servlet.uri': 'https://example.service-now.com/',
    ...properties,
  };
  const fields: Record<string, string> = {
    number: 'INC0010023',
    short_description: 'Checkout shows "error 500"',
    description: `Nobody can pay.\n${'x'.repeat(5000)}`,
    assignment_group: 'Platform',
    sys_mod_count: '3',
    sys_updated_by: 'sam',
  };
  const sent: { headers: Record<string, string>; endpoint: string; mid: string; body: string }[] =
    [];
  const error = vi.fn();
  class RESTMessageV2 {
    request = { headers: {} as Record<string, string>, endpoint: '', mid: '', body: '' };
    setHttpMethod(method: string) {
      expect(method).toBe('post');
    }
    setEndpoint(url: string) {
      this.request.endpoint = url;
    }
    setRequestHeader(name: string, value: string) {
      this.request.headers[name] = value;
    }
    setHttpTimeout() {}
    setMIDServer(name: string) {
      this.request.mid = name;
    }
    setRequestBody(body: string) {
      this.request.body = body;
    }
    execute() {
      const answer = answers[sent.length]!;
      sent.push(this.request);
      if (answer instanceof Error) throw answer;
      return { getStatusCode: () => answer };
    }
  }
  runInNewContext(script, {
    previous: null,
    current: {
      getTableName: () => table,
      getUniqueValue: () => 'abc123',
      getValue: (name: string) => fields[name] ?? null,
      getDisplayValue: (name: string) => fields[name] ?? null,
      isValidField: (name: string) => name in fields,
    },
    gs: { getProperty: (name: string, other?: string) => all[name] ?? other ?? null, error, sleep },
    sn_ws: { RESTMessageV2 },
  });
  return { sent, error };
}

describe('The business rule for ServiceNow', () => {
  it('sends the record once, with the token and a link', () => {
    const { sent, error } = runRule('incident', [202]);
    expect(sent).toHaveLength(1);
    expect(sent[0]).toMatchObject({
      endpoint: ADDRESS,
      mid: '',
      headers: { Authorization: 'Bearer the-token' },
    });
    const body = JSON.parse(sent[0]!.body);
    expect(body).toMatchObject({
      id: 'incident.created abc123 3',
      event: 'incident.created',
      record: {
        number: 'INC0010023',
        short_description: 'Checkout shows "error 500"',
        priority: '',
        url: 'https://example.service-now.com/nav_to.do?uri=incident.do%3Fsys_id%3Dabc123',
      },
    });
    expect(body.record.description).toHaveLength(4000);
    expect(error).not.toHaveBeenCalled();
  });

  it('names a change, and goes through the MID Server when one is set', () => {
    const { sent } = runRule('change_request', [202], { 'agents.mid_server': 'mid-1' });
    expect(sent[0]!.mid).toBe('mid-1');
    expect(JSON.parse(sent[0]!.body).event).toBe('change.waiting');
  });

  it('tries again with the same id when nobody answers, and says when it gave up', () => {
    const back = runRule('incident', [new Error('timeout'), 503, 202]);
    expect(new Set(back.sent.map((r) => JSON.parse(r.body).id)).size).toBe(1);
    expect(back.sent).toHaveLength(3);
    expect(back.error).not.toHaveBeenCalled();
    // A scoped application has no gs.sleep.
    const gone = runRule('incident', [503, 503, 503], {}, undefined);
    expect(gone.error).toHaveBeenCalledWith('No agent heard of INC0010023: the answer was 503');
  });

  it('does not repeat what was refused', () => {
    const { sent, error } = runRule('incident', [401]);
    expect(sent).toHaveLength(1);
    expect(error).toHaveBeenCalledWith('No agent heard of INC0010023: the answer was 401');
  });

  it('sends nothing for a change of the agent itself', () => {
    expect(runRule('incident', [], { 'agents.user': 'sam' }).sent).toHaveLength(0);
  });
});
