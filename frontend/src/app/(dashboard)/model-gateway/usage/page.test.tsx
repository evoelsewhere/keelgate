import { describe, expect, it, vi } from 'vitest';
import { redirect } from 'next/navigation';
import UsagePage from './page';

vi.mock('next/navigation', () => ({ redirect: vi.fn() }));

describe('/model-gateway/usage', () => {
  it('opens Analytics, which took its place', () => {
    UsagePage();
    expect(redirect).toHaveBeenCalledWith('/model-gateway/analytics');
  });
});
