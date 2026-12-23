import { act, render, screen } from '@testing-library/react';
import { hydrateRoot } from 'react-dom/client';
import { renderToString } from 'react-dom/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Text } from '@keelgate/hades';
import { fmtDateTime } from '@keelgate/utils';
import { LocalTime, RenderedAtProvider, TimeAgo } from './local-time';

const SYNCED = '2026-12-22T18:30:00Z';
const page = (renderedAt: number) => (
  <RenderedAtProvider value={renderedAt}>
    <Text>
      <LocalTime at={SYNCED} />, <TimeAgo at={SYNCED} />
    </Text>
  </RenderedAtProvider>
);

describe('a date in a page the server rendered', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllEnvs();
  });

  it('is taken over without an error, then shows the zone and the clock of the reader', async () => {
    const renderedAt = Date.parse('2026-12-22T18:34:59Z');
    vi.stubEnv('TZ', 'UTC');
    vi.setSystemTime(renderedAt);
    const box = document.createElement('div');
    box.innerHTML = renderToString(page(renderedAt));
    expect(box.textContent).toBe('Dec 22, 2026, 4m ago');

    vi.stubEnv('TZ', 'Asia/Ho_Chi_Minh');
    vi.setSystemTime(renderedAt + 2_000);
    const mismatch = vi.fn();
    await act(async () => {
      hydrateRoot(box, page(renderedAt), { onRecoverableError: mismatch });
    });
    expect(mismatch).not.toHaveBeenCalled();
    expect(box.textContent).toBe('Dec 23, 2026, 5m ago');
  });

  it('uses the format it is given', () => {
    vi.stubEnv('TZ', 'Asia/Ho_Chi_Minh');
    render(
      <Text>
        <LocalTime at={SYNCED} format={fmtDateTime} />
        {'; '}
        <TimeAgo at={null} format={(at) => (at === null ? 'Never' : at)} />
      </Text>,
    );
    expect(screen.getByText('Dec 23, 01:30 AM; Never')).toBeInTheDocument();
  });
});
