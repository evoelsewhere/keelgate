import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../_services/triggers-api', () => ({ updateSource: vi.fn() }));

import { SOURCE_TEMPLATES, sourceTemplate } from './source-templates';
import { TemplateSetup } from './template-setup';

const show = (id: string) =>
  render(
    <TemplateSetup
      template={sourceTemplate(id)}
      sourceId="src-1"
      address="https://api.example.com/api/v1/webhooks/src-1"
      secret="the-secret"
    />,
  );

describe('TemplateSetup', () => {
  afterEach(() => vi.restoreAllMocks());

  it.each(SOURCE_TEMPLATES.map((t) => t.id))('leaves no slot open for %s', (id) => {
    show(id);
    expect(document.body.textContent).not.toMatch(/\[\[/);
    expect(screen.getAllByRole('listitem')).toHaveLength(sourceTemplate(id).steps.length);
  });

  it('hands out a file with the address and the secret in it', async () => {
    let file: Blob | undefined;
    URL.createObjectURL = vi.fn((blob: Blob) => {
      file = blob;
      return 'blob:x';
    }) as never;
    URL.revokeObjectURL = vi.fn();
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    show('zabbix');
    fireEvent.click(screen.getByRole('button', { name: /zabbix-media-type.yaml/ }));
    expect(click).toHaveBeenCalledOnce();
    const text = await file!.text();
    expect(text).toContain("value: 'https://api.example.com/api/v1/webhooks/src-1'");
    expect(text).toContain("value: 'the-secret'");
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:x');
  });

  it('says with what it was tried, or that it was not', () => {
    show('grafana').unmount();
    show('zabbix');
    expect(screen.getByText(/tried with Zabbix 8.0.1 on 2026-12-27/)).toBeTruthy();
    show('dynatrace');
    expect(screen.getByText(/not tried on a live account yet/)).toBeTruthy();
  });
});
