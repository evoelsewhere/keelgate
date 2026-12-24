// What the dashboard's widgets have read, by URL. Widgets that need the same figures share one
// request, and only what a shown widget needs is read.

export type Resource<T = unknown> =
  | { status: 'loading' }
  | { status: 'ready'; data: T }
  /** `code` is the HTTP status, or 0 when the server was not reached. */
  | { status: 'failed'; code: number };

const LOADING: Resource = { status: 'loading' };

interface Entry {
  resource: Resource;
  listeners: Set<() => void>;
  reading: boolean;
}

export class ResourceStore {
  private readonly entries = new Map<string, Entry>();

  private entry(url: string): Entry {
    let entry = this.entries.get(url);
    if (!entry) {
      entry = { resource: LOADING, listeners: new Set(), reading: false };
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

  /** Reads everything a shown widget needs again. What is shown stays until the answer comes. */
  refresh(): void {
    for (const [url, entry] of this.entries) if (entry.listeners.size > 0) void this.read(url);
  }

  private set(entry: Entry, resource: Resource): void {
    entry.resource = resource;
    entry.listeners.forEach((listener) => listener());
  }

  private async read(url: string): Promise<void> {
    const entry = this.entry(url);
    if (entry.reading) return;
    entry.reading = true;
    const answer = await request(url);
    entry.reading = false;
    // A repeated read that fails keeps what was read before.
    if (answer.status === 'failed' && entry.resource.status === 'ready') return;
    this.set(entry, answer);
  }
}

async function request(url: string): Promise<Resource> {
  try {
    const res = await fetch(url, { cache: 'no-store' });
    if (!res.ok) return { status: 'failed', code: res.status };
    return { status: 'ready', data: await res.json() };
  } catch {
    return { status: 'failed', code: 0 };
  }
}
