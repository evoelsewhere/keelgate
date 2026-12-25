import { afterEach, describe, expect, it, vi } from 'vitest';
import { render } from '@testing-library/react';
import { TimeZoneCookie } from './time-zone-cookie';

const refresh = vi.hoisted(() => vi.fn());
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh }) }));
const zone = vi.hoisted(() => ({ name: 'Asia/Ho_Chi_Minh' }));
vi.mock('@keelgate/utils', () => ({ localTimeZone: () => zone.name }));

afterEach(() => {
  document.cookie = 'keelgate_time_zone=; Path=/; Max-Age=0';
  refresh.mockClear();
});

describe('TimeZoneCookie', () => {
  it('sends the zone once, and again when the person is in another one', () => {
    render(<TimeZoneCookie />);
    expect(document.cookie).toContain('keelgate_time_zone=Asia%2FHo_Chi_Minh');
    render(<TimeZoneCookie />);
    expect(refresh).toHaveBeenCalledTimes(1);

    zone.name = 'Europe/Paris';
    render(<TimeZoneCookie />);
    expect(document.cookie).toContain('keelgate_time_zone=Europe%2FParis');
    expect(refresh).toHaveBeenCalledTimes(2);
  });
});
