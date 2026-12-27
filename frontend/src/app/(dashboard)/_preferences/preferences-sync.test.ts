/** What a save does to the stored document, which another tab may have changed or nobody could read. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mergeWithDefaults, PREFERENCE_DEFAULTS, type UserPreferences } from './preferences.schema';
import { PreferencesSync, type PreferencesView } from './preferences-sync';

let stored: Record<string, unknown>;
let readable: boolean;
let writable: boolean;
let saves: Record<string, unknown>[];
let sync: PreferencesSync;
let views: PreferencesView[];

const ARRANGED = {
  dashboard: { widgets: [{ id: 'queue', size: 'full' }] },
  modelGateway: { favouriteModels: ['a', 'b'] },
  tables: { columns: { runs: { cost: false } } },
};

const width = (runs: number) => (p: UserPreferences) => ({
  ...p,
  runPanes: { ...p.runPanes, runs },
});
const favourites = (favouriteModels: string[]) => (p: UserPreferences) => ({
  ...p,
  modelGateway: { favouriteModels },
});
const open = (initial: UserPreferences | null) => sync.open(initial, (view) => views.push(view));

beforeEach(() => {
  vi.useFakeTimers();
  stored = structuredClone(ARRANGED);
  readable = writable = true;
  saves = [];
  views = [];
  sync = new PreferencesSync();
  vi.stubGlobal('fetch', async (_url: string, init?: RequestInit) => {
    if (init?.method !== 'PUT') {
      return readable ? Response.json(stored) : new Response('{}', { status: 502 });
    }
    if (!writable) return new Response('{}', { status: 502 });
    stored = JSON.parse(init.body as string) as Record<string, unknown>;
    saves.push(stored);
    return new Response(null, { status: 204 });
  });
});
afterEach(() => {
  sync.stop();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('PreferencesSync', () => {
  it('reads what the server could not, and shows it', async () => {
    open(null);
    expect(sync.view(null)).toEqual({ preferences: PREFERENCE_DEFAULTS, unread: true });
    await vi.advanceTimersByTimeAsync(0);
    expect(views.at(-1)).toEqual({ preferences: mergeWithDefaults(ARRANGED), unread: false });
    expect(saves).toEqual([]);
  });

  it('never writes over a document that cannot be read, and saves the change once it can', async () => {
    readable = false;
    open(null);
    sync.change(width(300));
    await vi.advanceTimersByTimeAsync(60_000);
    expect(saves).toEqual([]);
    expect(views.at(-1)?.preferences.runPanes.runs).toBe(300);

    readable = true;
    await vi.advanceTimersByTimeAsync(60_000);
    expect(saves).toEqual([{ ...ARRANGED, runPanes: { runs: 300 } }]);
    expect(views.at(-1)).toEqual({ preferences: mergeWithDefaults(saves[0]!), unread: false });
  });

  it('adds to and takes from the lists and tables that are stored, whatever was shown', async () => {
    readable = false;
    open(null);
    sync.change(favourites(['c']));
    sync.change((p) => ({
      ...p,
      tables: { ...p.tables, columns: { runs: { agent: false } } },
    }));
    readable = true;
    await vi.advanceTimersByTimeAsync(60_000);
    expect(stored).toMatchObject({
      modelGateway: { favouriteModels: ['a', 'b', 'c'] },
      tables: { columns: { runs: { cost: false, agent: false } } },
    });

    sync.change(favourites(['b', 'c']));
    await vi.advanceTimersByTimeAsync(500);
    expect(stored).toMatchObject({ modelGateway: { favouriteModels: ['b', 'c'] } });
  });

  it('keeps what another tab saved, and shows it', async () => {
    open(PREFERENCE_DEFAULTS);
    sync.change(width(300));
    await vi.advanceTimersByTimeAsync(500);
    expect(saves).toEqual([{ ...ARRANGED, runPanes: { runs: 300 } }]);
    expect(views.at(-1)?.preferences.modelGateway.favouriteModels).toEqual(['a', 'b']);
  });

  it('saves a change that did not land with the next try, also after its page is left', async () => {
    writable = false;
    const leave = open(mergeWithDefaults(ARRANGED));
    sync.change(width(300));
    leave();
    await vi.advanceTimersByTimeAsync(500);
    expect(saves).toEqual([]);
    writable = true;
    await vi.advanceTimersByTimeAsync(2_000);
    expect(saves).toEqual([{ ...ARRANGED, runPanes: { runs: 300 } }]);
  });

  it('does not lose a change made while a save is on its way', async () => {
    open(mergeWithDefaults(ARRANGED));
    sync.change(width(300));
    const first = sync.flush();
    sync.change(width(320));
    await first;
    expect(sync.view(null).preferences.runPanes.runs).toBe(320);
    await vi.advanceTimersByTimeAsync(500);
    expect(stored).toMatchObject({ runPanes: { runs: 320 } });
  });
});
