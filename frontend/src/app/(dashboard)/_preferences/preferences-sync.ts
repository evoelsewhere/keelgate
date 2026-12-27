import { mergeWithDefaults, PREFERENCE_DEFAULTS, serializeSparse } from './preferences.schema';
import type { UserPreferences } from './preferences.schema';

const URL = '/api/preferences';
const SAVE_AFTER_MS = 500;
const GIVE_UP_MS = 10_000;
const RETRY_MS = { first: 2_000, longest: 60_000 };

/** What a change made of the preferences that were shown. */
interface Change {
  before: UserPreferences;
  after: UserPreferences;
}

export interface PreferencesView {
  preferences: UserPreferences;
  /** The stored document could not be read yet, so these are the defaults with what was changed since. */
  unread: boolean;
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const isRecord = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v);
const isStrings = (v: unknown): v is string[] =>
  Array.isArray(v) && v.every((x) => typeof x === 'string');

/**
 * `stored` with what differs between `before` and `after`, and nothing else of them: a list of
 * strings, such as the favourites, gains and loses single entries.
 */
function changed(stored: unknown, before: unknown, after: unknown): unknown {
  if (same(before, after)) return stored;
  if (isRecord(stored) && isRecord(after)) {
    const from = isRecord(before) ? before : {};
    const next = { ...stored };
    for (const key of new Set([...Object.keys(from), ...Object.keys(after)])) {
      if (key in after) next[key] = changed(stored[key], from[key], after[key]);
      else delete next[key];
    }
    return next;
  }
  if (isStrings(stored) && isStrings(before) && isStrings(after)) {
    const kept = stored.filter((x) => after.includes(x) || !before.includes(x));
    return [...kept, ...after.filter((x) => !before.includes(x) && !kept.includes(x))];
  }
  return after;
}

const apply = (stored: UserPreferences, changes: Change[]) =>
  changes.reduce((p, c) => changed(p, c.before, c.after) as UserPreferences, stored);

/** The stored preferences, or null when they could not be read. */
async function readStored(): Promise<UserPreferences | null> {
  try {
    const res = await fetch(URL, { cache: 'no-store', signal: AbortSignal.timeout(GIVE_UP_MS) });
    const raw: unknown = res.ok ? await res.json() : null;
    return isRecord(raw) ? mergeWithDefaults(raw) : null;
  } catch {
    return null;
  }
}

/** False when it is worth another try. A refused document is dropped: it would be refused again. */
async function write(preferences: UserPreferences): Promise<boolean> {
  try {
    const res = await fetch(URL, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(serializeSparse(preferences)),
      signal: AbortSignal.timeout(GIVE_UP_MS),
    });
    return res.ok || res.status < 500;
  } catch {
    return false;
  }
}

/** One tab at a time, where the browser can do that, so that none writes between a read and its write. */
async function alone(run: () => Promise<void>): Promise<void> {
  if ('locks' in navigator) await navigator.locks.request('keelgate-preferences', run);
  else await run();
}

/**
 * The preferences of this window. The dashboard and the chat and run pages each have a provider, and
 * the browser's Back can bring a page back with the preferences it was first drawn with, so what was
 * changed is kept here. Only used in the browser, and gone with the window's page.
 *
 * A save reads the stored document and puts only what was changed into it. What another tab saved
 * stays, and a document that cannot be read is not written.
 */
export class PreferencesSync {
  private shown: UserPreferences | null = null;
  private read = false;
  private touched = false;
  private unsaved: Change[] = [];
  private timer: ReturnType<typeof setTimeout> | null = null;
  private retryMs = RETRY_MS.first;
  private last: Promise<void> = Promise.resolve();
  private listeners = new Set<(view: PreferencesView) => void>();

  /** What a page shows that the server drew with `initial`, or with null when it could not read them. */
  view(initial: UserPreferences | null): PreferencesView {
    const unread = !this.read && !initial;
    if (this.shown && (!initial || (this.touched && this.read))) {
      return { preferences: this.shown, unread };
    }
    return { preferences: apply(initial ?? PREFERENCE_DEFAULTS, this.unsaved), unread };
  }

  /** Follows the preferences from a page that is drawn with `initial`. Returns the way out. */
  open(initial: UserPreferences | null, listener: (view: PreferencesView) => void): () => void {
    this.shown = this.view(initial).preferences;
    if (initial) this.read = true;
    this.listeners.add(listener);
    if (!this.read) void this.save();
    return () => this.listeners.delete(listener);
  }

  change(updater: (prev: UserPreferences) => UserPreferences): void {
    const before = this.shown ?? PREFERENCE_DEFAULTS;
    const after = updater(before);
    this.unsaved.push({ before, after });
    this.touched = true;
    this.show(after);
    this.saveAfter(SAVE_AFTER_MS);
  }

  /** Sends a pending save at once and resolves when the last save has landed or failed. */
  flush(): Promise<void> {
    return this.unsaved.length > 0 ? this.save() : this.last;
  }

  stop(): void {
    this.listeners.clear();
    if (this.timer) clearTimeout(this.timer);
  }

  private show(next: UserPreferences): void {
    this.shown = next;
    for (const listener of this.listeners) listener({ preferences: next, unread: !this.read });
  }

  private saveAfter(ms: number): void {
    if (this.timer) clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.save(), ms);
  }

  // Saves run one after another: an earlier document can never land after a later one.
  private save(): Promise<void> {
    if (this.timer) clearTimeout(this.timer);
    this.last = this.last.then(() => alone(() => this.exchange())).catch(() => undefined);
    return this.last;
  }

  private async exchange(): Promise<void> {
    const count = this.unsaved.length;
    if (count === 0 && this.read) return;
    const stored = await readStored();
    const next = stored && apply(stored, this.unsaved.slice(0, count));
    if (!next || (count > 0 && !(await write(next)))) {
      this.saveAfter(this.retryMs);
      this.retryMs = Math.min(this.retryMs * 2, RETRY_MS.longest);
      return;
    }
    this.retryMs = RETRY_MS.first;
    this.unsaved = this.unsaved.slice(count);
    const now = apply(next, this.unsaved);
    if (this.read && same(now, this.shown)) return;
    this.read = true;
    this.show(now);
  }
}
