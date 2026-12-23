'use client';

/**
 * @tier 3 — skills/drafts-scoped. One preview: reads it, then reads the plugins that are chosen or
 * opened, a few at a time.
 */

import { useCallback, useEffect, useRef, useState } from 'react';
import type { SkillDraft } from '@keelgate/shared/api';
import { fetchDraft, fetchDraftPlugin } from '../../../_services/sources-api';
import type { SkillsLoadError } from '../../../_types';

/** skills-service reads two repositories at once on one replica; a third request waits for one. */
const AT_ONCE = 3;

export type DraftLoad =
  | { status: 'loading' }
  | { status: 'expired' }
  | { status: 'error'; error: SkillsLoadError }
  | { status: 'ready'; draft: SkillDraft };

export function useDraft(id: string) {
  const [load, setLoad] = useState<DraftLoad>({ status: 'loading' });
  /** Plugins whose answer from the plugin route, with the file contents, is in the draft. */
  const [fetched, setFetched] = useState<ReadonlySet<string>>(new Set());
  const [errors, setErrors] = useState<Readonly<Record<string, string>>>({});
  const [wanted, setWanted] = useState<readonly string[]>([]);
  const inFlight = useRef(new Set<string>());
  /** Counts finished reads, so that the queue moves on. */
  const [done, setDone] = useState(0);
  const expire = useCallback(() => setLoad({ status: 'expired' }), []);

  const read = useCallback(
    () =>
      fetchDraft(id).then((res) => {
        if (!res.error) setLoad({ status: 'ready', draft: res.data });
        else if (res.error.status === 404) expire();
        else setLoad({ status: 'error', error: res.error });
      }),
    [id, expire],
  );

  useEffect(() => {
    void read();
  }, [read]);

  const reload = useCallback(() => {
    setLoad({ status: 'loading' });
    return read();
  }, [read]);

  const expiresAt = load.status === 'ready' ? load.draft.expiresAt : null;
  useEffect(() => {
    if (!expiresAt) return;
    const timer = setTimeout(expire, Math.max(0, Date.parse(expiresAt) - Date.now()));
    return () => clearTimeout(timer);
  }, [expiresAt, expire]);

  const draft = load.status === 'ready' ? load.draft : null;

  useEffect(() => {
    if (!draft) return;
    // A read plugin with changed files is asked for again, for their contents.
    const changed = draft.plugins
      .filter((p) => p.read && (!!p.changes?.length || p.skills.some((s) => s.changes.length > 0)))
      .map((p) => p.name);
    for (const name of new Set([...wanted, ...changed])) {
      if (inFlight.current.size >= AT_ONCE) break;
      const plugin = draft.plugins.find((p) => p.name === name);
      if (!plugin || plugin.reason || fetched.has(name) || errors[name]) continue;
      if (plugin.read && !changed.includes(name)) continue;
      if (inFlight.current.has(name)) continue;
      inFlight.current.add(name);
      void fetchDraftPlugin(id, name).then((res) => {
        inFlight.current.delete(name);
        if (res.error) {
          if (res.error.status === 404) expire();
          else setErrors((prev) => ({ ...prev, [name]: res.error.message }));
        } else {
          setFetched((prev) => new Set(prev).add(name));
          setLoad((prev) =>
            prev.status !== 'ready'
              ? prev
              : {
                  status: 'ready',
                  draft: {
                    ...prev.draft,
                    plugins: prev.draft.plugins.map((p) => (p.name === name ? res.data : p)),
                  },
                },
          );
        }
        setDone((n) => n + 1);
      });
    }
  }, [draft, wanted, fetched, errors, done, id, expire]);

  /** Asks for these plugins to be read. */
  const want = useCallback((names: string[]) => {
    setWanted((prev) => {
      const added = names.filter((n) => !prev.includes(n));
      return added.length ? [...prev, ...added] : prev;
    });
  }, []);

  const retry = useCallback((name: string) => {
    setErrors((prev) => {
      const next = { ...prev };
      delete next[name];
      return next;
    });
  }, []);

  return { load, errors, want, retry, reload, expire };
}
