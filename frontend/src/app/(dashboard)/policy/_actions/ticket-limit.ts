'use server';

import { getSession, isSessionValid } from '@keelgate/server/session';
import { deleteTicketLimit, putTicketLimit } from '../_services/policy-server';
import type { TicketLimit } from '../_types/api';

type ActionResult<T> = { ok: true; data: T } | { ok: false; status: number; message: string };

const SIGNED_OUT = { ok: false, status: 401, message: 'Unauthorized' } as const;

export async function putTicketLimitAction(limitUsd: number): Promise<ActionResult<TicketLimit>> {
  const session = await getSession();
  if (!isSessionValid(session)) return SIGNED_OUT;
  return putTicketLimit(session.accessToken, limitUsd);
}

export async function deleteTicketLimitAction(): Promise<ActionResult<void>> {
  const session = await getSession();
  if (!isSessionValid(session)) return SIGNED_OUT;
  return deleteTicketLimit(session.accessToken);
}
