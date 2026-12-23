import 'server-only';
import { NextResponse } from 'next/server';
import { readJsonObject } from '@keelgate/server/route-helpers';
import type { BundleSkillRef, PluginRef, UpdateBundleRequest } from '@keelgate/shared/api';

const validRefs = (value: unknown): value is BundleSkillRef[] =>
  Array.isArray(value) &&
  value.every((ref) => typeof ref?.marketplace === 'string' && typeof ref.path === 'string');

const validPlugins = (value: unknown): value is PluginRef[] =>
  Array.isArray(value) &&
  value.every((ref) => typeof ref?.source === 'string' && typeof ref.name === 'string');

export async function readBundleBody(
  req: Request,
): Promise<(UpdateBundleRequest & { slug?: string }) | null> {
  const body = await readJsonObject<Record<string, unknown>>(req);
  for (const field of ['slug', 'name', 'description']) {
    if (field in body && typeof body[field] !== 'string') return null;
  }
  for (const field of ['skills', 'add_skills', 'remove_skills']) {
    if (field in body && !validRefs(body[field])) return null;
  }
  for (const field of ['plugins', 'add_plugins', 'remove_plugins']) {
    if (field in body && !validPlugins(body[field])) return null;
  }
  return body as UpdateBundleRequest & { slug?: string };
}

export const invalidBody = () =>
  NextResponse.json(
    { code: 'invalid_request', message: 'Invalid bundle request.' },
    { status: 400 },
  );
