'use client';

/** @tier 3 — settings-scoped. Saves or restores one setting and keeps what went wrong. */

import { useState } from 'react';
import type { SettingKey, ThemeFault } from '../_types';
import { resetSetting, saveSetting, type Result } from '../_services/settings-api';

export interface SettingChange {
  busy: boolean;
  error: string | null;
  /** The faults of a theme the server refused. */
  faults: ThemeFault[];
  saved: boolean;
  save: (value: unknown, version: number) => Promise<boolean>;
  restore: () => Promise<boolean>;
  /** Drops the outcome of the last change, when the person edits again. */
  clear: () => void;
}

/**
 * `onChanged` reads the settings again. `onStale` drops what was typed, when someone else changed
 * the setting meanwhile.
 */
export function useSettingChange(
  key: SettingKey,
  onChanged: () => void,
  onStale: () => void,
): SettingChange {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [faults, setFaults] = useState<ThemeFault[]>([]);
  const [saved, setSaved] = useState(false);

  function clear() {
    setError(null);
    setFaults([]);
    setSaved(false);
  }

  async function run(change: () => Promise<Result<unknown>>): Promise<boolean> {
    if (busy) return false;
    setBusy(true);
    clear();
    const res = await change();
    setBusy(false);
    if (res.ok) {
      setSaved(true);
      onChanged();
      return true;
    }
    setError(res.message);
    setFaults(res.errors ?? []);
    if (res.status === 409) {
      onStale();
      onChanged();
    }
    return false;
  }

  return {
    busy,
    error,
    faults,
    saved,
    clear,
    save: (value, version) => run(() => saveSetting(key, value, version)),
    restore: () => run(() => resetSetting(key)),
  };
}
