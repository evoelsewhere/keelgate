/**
 * The appearance saved in the console, as identity serves it to anyone. It is read at most every 10
 * seconds, and an identity service that does not answer leaves the last good answer in use: no page,
 * sign-in included, depends on it.
 */
import 'server-only';

const KEPT_MS = 10_000;
const TIMEOUT_MS = 2_000;

export interface Appearance {
  readonly product_name: string;
  readonly product_name_source: 'default' | 'console' | 'file';
  readonly theme: string | null;
  readonly theme_hash?: string;
}

interface Cache {
  appearance: Appearance | null;
  checkedAt: number | null;
  pending: Promise<void> | null;
}

// Pages and route handlers are separate module graphs in one process; a save in a route has to
// reach the copy the pages read.
const shared = globalThis as typeof globalThis & { __appearance?: Cache };

function cache(): Cache {
  shared.__appearance ??= { appearance: null, checkedAt: null, pending: null };
  return shared.__appearance;
}

function isAppearance(value: unknown): value is Appearance {
  if (typeof value !== 'object' || value === null) return false;
  const a = value as Record<string, unknown>;
  return (
    typeof a.product_name === 'string' &&
    (a.product_name_source === 'default' ||
      a.product_name_source === 'console' ||
      a.product_name_source === 'file') &&
    (a.theme === null || typeof a.theme === 'string')
  );
}

async function read(state: Cache): Promise<void> {
  const base = process.env.KEELGATE_API_URL?.replace(/\/$/, '');
  if (!base) return;
  try {
    const res = await fetch(`${base}/identity/appearance`, {
      cache: 'no-store',
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
    if (!res.ok) throw new Error(`status ${res.status}`);
    const body: unknown = await res.json();
    if (!isAppearance(body)) throw new Error('unexpected answer');
    state.appearance = body;
  } catch (err) {
    console.warn(
      `[theme] the saved appearance was not read, keeping the last one: ${(err as Error).message}`,
    );
  }
}

/** The last appearance identity answered with, or null when it never did. */
export async function savedAppearance(): Promise<Appearance | null> {
  const state = cache();
  if (state.checkedAt === null || Date.now() - state.checkedAt >= KEPT_MS) {
    state.pending ??= read(state).finally(() => {
      state.checkedAt = Date.now();
      state.pending = null;
    });
    await state.pending;
  }
  return state.appearance;
}

/** Makes the next page read the appearance again, after a change made here. */
export function forgetAppearance(): void {
  const state = shared.__appearance;
  if (!state) return;
  // A read that started before the change must not count as fresh.
  shared.__appearance = { appearance: state.appearance, checkedAt: null, pending: null };
}
