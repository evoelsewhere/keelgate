import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { TicketLimitCard } from './ticket-limit-card';

const actions = vi.hoisted(() => ({ put: vi.fn(), remove: vi.fn() }));
vi.mock('../../../policy/_actions/ticket-limit', () => ({
  putTicketLimitAction: actions.put,
  deleteTicketLimitAction: actions.remove,
}));

const LIMIT = { tenant_id: 't', limit_usd: 20, source: 'api' as const };
const onSaved = vi.fn();
const card = (over: Partial<Parameters<typeof TicketLimitCard>[0]> = {}) =>
  renderWithProviders(
    <TicketLimitCard limit={null} unread={false} canWrite onSaved={onSaved} {...over} />,
  );

describe('TicketLimitCard', () => {
  beforeEach(() => vi.clearAllMocks());

  it('sets a limit where there is none', async () => {
    actions.put.mockResolvedValue({ ok: true });
    card();
    expect(screen.getByText('No ticket limit')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Set a ticket limit' }));
    const save = screen.getByRole('button', { name: 'Save' });
    expect(save).toBeDisabled();
    const input = screen.getByLabelText('Limit in US dollars');
    for (const refused of ['0', '-3', '1000001']) {
      await userEvent.clear(input);
      await userEvent.type(input, refused);
      expect(save).toBeDisabled();
    }
    await userEvent.clear(input);
    await userEvent.type(input, '12.5');
    await userEvent.click(save);
    expect(actions.put).toHaveBeenCalledWith(12.5);
    expect(onSaved).toHaveBeenCalledOnce();
  });

  it('removes a limit, and keeps the dialog with the reason when that fails', async () => {
    actions.remove.mockResolvedValueOnce({ ok: false, message: 'managed by a file' });
    card({ limit: LIMIT });
    expect(screen.getByText('Ticket limit, $20.00')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Edit ticket limit' }));
    await userEvent.click(screen.getByRole('button', { name: 'Remove' }));
    expect(await screen.findByText('managed by a file')).toBeVisible();
    expect(onSaved).not.toHaveBeenCalled();
    actions.remove.mockResolvedValueOnce({ ok: true });
    await userEvent.click(screen.getByRole('button', { name: 'Remove' }));
    expect(onSaved).toHaveBeenCalledOnce();
  });

  it('cannot be changed when a file sets it, or without the right', () => {
    const { unmount } = card({ limit: { ...LIMIT, source: 'declared' } });
    expect(screen.queryByRole('button', { name: /ticket limit/ })).toBeNull();
    unmount();
    card({ limit: LIMIT, canWrite: false });
    expect(screen.getByRole('button', { name: 'Edit ticket limit' })).toBeDisabled();
  });

  it('does not say that there is none when it could not be read', () => {
    card({ unread: true });
    expect(screen.getByText('The ticket limit did not load')).toBeVisible();
    expect(screen.queryByText('No ticket limit')).toBeNull();
    expect(screen.queryByRole('button')).toBeNull();
  });
});
