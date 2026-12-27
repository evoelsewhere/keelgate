/**
 * /api/agents/factories/{id}: one factory with its agents and triggers, its name and description, and its end. With
 * ?agents=general the agents of a deleted factory go to General.
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { deleteFactory, getFactory, updateFactory } from '@keelgate/server/factories-client';
import { GENERAL_FACTORY, type FactoryWrite } from '@keelgate/shared/api';

export const GET = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    return NextResponse.json(await getFactory(session.accessToken, id));
  } catch (err) {
    return refusal(err);
  }
});

export const PATCH = withAuth<{ id: string }>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const body = await readJsonObject<Partial<FactoryWrite>>(req);
  try {
    return NextResponse.json(await updateFactory(session.accessToken, id, body));
  } catch (err) {
    return refusal(err);
  }
});

export const DELETE = withAuth<{ id: string }>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const release = new URL(req.url).searchParams.get('agents') === GENERAL_FACTORY;
  try {
    await deleteFactory(session.accessToken, id, release);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
