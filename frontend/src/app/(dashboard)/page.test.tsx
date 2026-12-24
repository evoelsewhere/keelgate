import { describe, expect, it, vi } from 'vitest';
import { APP_ROUTES } from '@keelgate/lib/routing';

const redirect = vi.hoisted(() => vi.fn());
vi.mock('next/navigation', () => ({ redirect }));

import HomeRoute from './page';

describe('HomeRoute', () => {
  it('sends / to the Dashboard', () => {
    HomeRoute();
    expect(redirect).toHaveBeenCalledWith(APP_ROUTES.dashboard);
  });
});
