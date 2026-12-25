// Stands in for policy/_actions/ticket-limit.ts in Storybook. The real module is a server action
// file ('use server') whose policy client is server-only, so it cannot be bundled for the browser.
// The export types keep these in step with the real actions.
import type {
  deleteTicketLimitAction as DeleteTicketLimit,
  putTicketLimitAction as PutTicketLimit,
} from '../../src/app/(dashboard)/policy/_actions/ticket-limit';

const notConnected = {
  ok: false as const,
  status: 503,
  message: 'Not connected. This is Storybook.',
};

export const putTicketLimitAction: typeof PutTicketLimit = async () => notConnected;
export const deleteTicketLimitAction: typeof DeleteTicketLimit = async () => notConnected;
