import { describe, expect, it } from 'vitest';
import { SOURCE_TEMPLATES, sourceTemplate } from '../_components/trigger-wizard/source-templates';
import { chosenTemplate, fillTemplate, refill, templateIcon } from './source-template';

describe('source templates', () => {
  it('put the address and the secret in every place that asks for them', () => {
    expect(fillTemplate('[[address]]?a=[[secret]]&b=[[secret]]', 'https://x', '$& s')).toBe(
      'https://x?a=$& s&b=$& s',
    );
  });

  it('have a mark each, and the bell stands for one the console does not know', () => {
    for (const template of SOURCE_TEMPLATES) expect(templateIcon(template)).toBe(template.icon);
    expect(templateIcon({ ...sourceTemplate('datadog'), icon: 'toString' })).toBe('bell');
  });

  it('start from the named trigger, or from the first one', () => {
    const sentry = sourceTemplate('sentry');
    expect(chosenTemplate(sentry, 'An issue that came back')?.trigger).toBe(sentry.triggers[1]);
    expect(chosenTemplate(sentry, '')?.trigger).toBe(sentry.triggers[0]);
    expect(chosenTemplate(null, 'x')).toBeNull();
  });

  it('change only what is blank or came from the last template', () => {
    const blank = { name: '', newSourceName: '', promptTemplate: '' };
    const datadog = chosenTemplate(sourceTemplate('datadog'), '');
    const filled = refill(blank, null, datadog);
    expect(filled).toMatchObject({ name: 'datadog-alerts', newSourceName: 'datadog' });
    const sentry = chosenTemplate(sourceTemplate('sentry'), '');
    expect(refill({ ...filled, name: 'mine' }, datadog, sentry)).toMatchObject({
      name: 'mine',
      newSourceName: 'sentry',
    });
    expect(refill(filled, datadog, sentry).name).toBe('sentry-events');
    expect(refill(filled, datadog, null)).toEqual(blank);
  });
});
