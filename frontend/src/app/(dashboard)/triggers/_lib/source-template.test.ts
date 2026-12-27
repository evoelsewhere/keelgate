import { describe, expect, it } from 'vitest';
import { DATADOG_TEMPLATE } from '../_components/trigger-wizard/datadog-template';
import { fillTemplate, refill, templateIcon } from './source-template';

describe('source templates', () => {
  it('put the address and the secret in every place that asks for them', () => {
    expect(fillTemplate('[[address]]?a=[[secret]]&b=[[secret]]', 'https://x', '$& s')).toBe(
      'https://x?a=$& s&b=$& s',
    );
  });

  it('fall back to the bell for a mark the console does not have', () => {
    expect(templateIcon(DATADOG_TEMPLATE)).toBe('datadog');
    expect(templateIcon({ ...DATADOG_TEMPLATE, icon: 'toString' })).toBe('bell');
  });

  it('change only what is blank or came from the last template', () => {
    const blank = { name: '', newSourceName: '', promptTemplate: '' };
    const filled = refill(blank, null, DATADOG_TEMPLATE);
    expect(filled).toMatchObject({ name: 'datadog-alerts', newSourceName: 'datadog' });
    const other = { ...DATADOG_TEMPLATE, id: 'zabbix' };
    expect(refill({ ...filled, name: 'mine' }, DATADOG_TEMPLATE, other)).toMatchObject({
      name: 'mine',
      newSourceName: 'zabbix',
    });
    expect(refill(filled, DATADOG_TEMPLATE, null)).toEqual(blank);
  });
});
