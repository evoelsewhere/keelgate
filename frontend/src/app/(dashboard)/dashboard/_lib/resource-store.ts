// What the dashboard's widgets have read, by URL. Widgets that need the same figures share one
// request, and only what a shown widget needs is read.

export type Resource<T = unknown> =
  | { status: 'loading' }
  | { status: 'ready'; data: T }
  /** `code` is the HTTP status, or 0 when the server was not reached. */
  | { status: 'failed'; code: number };

const LOADING: Resource = { status: 'loading' };

/** How often a figure is read again while the page is in view. */
export const REFRESH_MS = 30_000;
/** Figures over months hardly move in half a minute, and cost the most to count. */
export const SLOW_REFRESH_MS = 300_000;
/** So many reads run at once. The others wait, so that a page full of widgets is no burst. */
export const MAX_READS = 6;

const isSlow = (url: string) => /[?&](period=(30|90)d|days=(30|90))(&|$)/.test(url);

/** How current what is shown is, over the figures that are read every half minute. */
export interface Freshness {
  /** When the oldest of them was read, null before the first. */
  readAt: number | null;
  /** The last try to read one of them again failed. */
  failing: boolean;
}

const NOTHING_READ: Freshness = { readAt: null, failing: false };

interface Entry {
  resource: Resource;
  listeners: Set<() => void>;
  reading: boolean;
  /** When it was last read, 0 before the first answer. */
  readAt: number;
  /** When it was last asked for, whatever came of it. */
  triedAt: number;
  /** The last read failed; `resource` may still hold what was read before. */
  failing: boolean;
}

export class ResourceStore {
  private readonly entries = new Map<string, Entry>();
  private readonly watchers = new Set<() => void>();
  private readonly waiting: (() => void)[] = [];
  private running = 0;
  private fresh: Freshness = NOTHING_READ;

  private entry(url: string): Entry {
    let entry = this.entries.get(url);
    if (!entry) {
      entry = {
        resource: LOADING,
        listeners: new Set(),
        reading: false,
        readAt: 0,
        triedAt: 0,
        failing: false,
      };
      this.entries.set(url, entry);
    }
    return entry;
  }

  /** The first widget to need a URL starts its read; one that comes back to it reads it again. */
  subscribe(url: string, listener: () => void): () => void {
    const entry = this.entry(url);
    entry.listeners.add(listener);
    if (entry.listeners.size === 1) void this.read(url);
    return () => {
      entry.listeners.delete(listener);
    };
  }

  get(url: string): Resource {
    return this.entries.get(url)?.resource ?? LOADING;
  }

  /** Reads a failed resource again, showing that it loads. */
  retry(url: string): void {
    this.set(this.entry(url), LOADING);
    void this.read(url);
  }

  /** Reads what a shown widget needs and is due again. What is shown stays until the answer comes. */
  refresh(now = Date.now()): void {
    for (const [url, entry] of this.entries) {
      const due = entry.triedAt + (isSlow(url) ? SLOW_REFRESH_MS : REFRESH_MS);
      if (entry.listeners.size > 0 && now >= due) void this.read(url);
    }
  }

  /** Calls `watcher` whenever `freshness` may have changed. */
  watch(watcher: () => void): () => void {
    this.watchers.add(watcher);
    return () => {
      this.watchers.delete(watcher);
    };
  }

  /** The same object until something in it changes. */
  freshness(): Freshness {
    return this.fresh;
  }

  private set(entry: Entry, resource: Resource): void {
    entry.resource = resource;
    entry.listeners.forEach((listener) => listener());
  }

  private async read(url: string): Promise<void> {
    const entry = this.entry(url);
    if (entry.reading) return;
    entry.reading = true;
    await this.slot();
    entry.triedAt = Date.now();
    const answer = await request(url);
    this.release();
    entry.reading = false;
    entry.failing = answer.status === 'failed';
    if (answer.status === 'ready') entry.readAt = Date.now();
    // A repeated read that fails keeps what was read before.
    if (answer.status !== 'failed' || entry.resource.status !== 'ready') this.set(entry, answer);
    this.noteFreshness();
  }

  private slot(): Promise<void> {
    if (this.running < MAX_READS) {
      this.running += 1;
      return Promise.resolve();
    }
    return new Promise((resolve) => this.waiting.push(resolve));
  }

  /** Hands the slot to the next read that waits, or gives it back. */
  private release(): void {
    const next = this.waiting.shift();
    if (next) next();
    else this.running -= 1;
  }

  private noteFreshness(): void {
    const shown = [...this.entries].filter(([url, e]) => e.listeners.size > 0 && !isSlow(url));
    const read = shown.map(([, e]) => e.readAt).filter((at) => at > 0);
    const next: Freshness = {
      readAt: read.length > 0 ? Math.min(...read) : null,
      failing: shown.some(([, e]) => e.failing && !refused(e.resource)),
    };
    if (next.readAt === this.fresh.readAt && next.failing === this.fresh.failing) return;
    this.fresh = next;
    this.watchers.forEach((watcher) => watcher());
  }
}

/** A person without the right to a figure is not waiting for it. */
const refused = (resource: Resource) => resource.status === 'failed' && resource.code === 403;

async function request(url: string): Promise<Resource> {
  try {
    const res = await fetch(url, { cache: 'no-store' });
    if (!res.ok) return { status: 'failed', code: res.status };
    return { status: 'ready', data: await res.json() };
  } catch {
    return { status: 'failed', code: 0 };
  }
}
