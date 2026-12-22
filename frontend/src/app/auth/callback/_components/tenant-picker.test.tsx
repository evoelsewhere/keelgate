import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { TenantPicker } from './tenant-picker';

const tenants = (n: number) =>
  Array.from({ length: n }, (_, i) => ({ id: `t${i}`, displayName: `Tenant ${i}` }));

describe('TenantPicker', () => {
  it.each([
    [7, false],
    [8, true],
  ])('has a search field from eight tenants on (%i)', (count, searchable) => {
    render(<TenantPicker tenants={tenants(count)} onPick={vi.fn()} />);
    expect(screen.queryByRole('textbox', { name: 'Search tenants' }) !== null).toBe(searchable);
  });

  it('keeps the opening row enabled, disables the others and takes no second pick', async () => {
    const onPick = vi.fn();
    const user = userEvent.setup();
    render(<TenantPicker tenants={tenants(2)} pickingId="t1" onPick={onPick} />);
    const opening = screen.getByRole('button', { name: 'Tenant 1' });
    expect(opening).toBeEnabled();
    expect(opening).toHaveAttribute('aria-busy', 'true');
    expect(screen.getByRole('button', { name: 'Tenant 0' })).toBeDisabled();
    await user.click(opening);
    expect(onPick).not.toHaveBeenCalled();
  });
});
