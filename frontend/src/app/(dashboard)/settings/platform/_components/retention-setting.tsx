'use client';

/** @tier 3 — settings-scoped. How long events are kept. A shorter time deletes events for good. */

import { useState } from 'react';
import { Button, ConfirmDialog, FormField, Input, Stack } from '@keelgate/hades';
import type { RetentionSetting } from '../_types';
import { SettingCard } from './setting-card';
import { useSettingChange } from './use-setting-change';

const MIN_DAYS = 1;
const MAX_DAYS = 3650;

const days = (n: number) => (n === 1 ? '1 day' : `${n.toLocaleString('en-US')} days`);

export interface RetentionCardProps {
  setting: RetentionSetting;
  editable: boolean;
  onChanged: () => void;
}

export function RetentionCard({ setting, editable, onChanged }: RetentionCardProps) {
  const [draft, setDraft] = useState<string | null>(null);
  /** The shorter time being confirmed, and whether it is the default. */
  const [shorter, setShorter] = useState<{ days: number; restore: boolean } | null>(null);
  const change = useSettingChange('event_retention_days', onChanged, () => setDraft(null));
  const value = draft ?? String(setting.value);
  const canChange = editable && setting.source !== 'file';
  const entered = /^\d+$/.test(value.trim()) ? Number(value) : null;
  const valid = entered !== null && entered >= MIN_DAYS && entered <= MAX_DAYS;
  const ready = draft !== null && valid && entered !== setting.value;

  async function apply(next: number, restore: boolean) {
    const done = restore ? await change.restore() : await change.save(next, setting.version);
    setShorter(null);
    if (done) setDraft(null);
  }

  function ask(next: number, restore: boolean) {
    change.clear();
    if (next < setting.value) setShorter({ days: next, restore });
    else void apply(next, restore);
  }

  return (
    <>
      <SettingCard
        title="Days events are kept"
        description="Older events are deleted. An organization with a time of its own keeps that one."
        setting={setting}
        defaultText={days(setting.default)}
        error={change.error}
        saved={change.saved}
        actions={
          canChange && (
            <>
              <Button
                size="sm"
                disabled={!ready || change.busy}
                onClick={() => ready && ask(entered, false)}
              >
                Save days
              </Button>
              {setting.source === 'console' && (
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={change.busy}
                  onClick={() => {
                    setDraft(null);
                    ask(setting.default, true);
                  }}
                >
                  Restore default days
                </Button>
              )}
            </>
          )
        }
      >
        <Stack maxWidth="prose">
          <FormField
            label="Days"
            hint={`From ${MIN_DAYS} to ${MAX_DAYS.toLocaleString('en-US')}.`}
            {...(!valid && { error: `Enter a whole number from ${MIN_DAYS} to ${MAX_DAYS}.` })}
          >
            <Input
              type="number"
              inputMode="numeric"
              min={MIN_DAYS}
              max={MAX_DAYS}
              value={value}
              readOnly={!canChange}
              onChange={(e) => {
                setDraft(e.target.value);
                change.clear();
              }}
            />
          </FormField>
        </Stack>
      </SettingCard>
      {shorter && (
        <ConfirmDialog
          open
          title="Delete older events?"
          description={`Only the events of the last ${days(shorter.days)} remain, instead of ${days(setting.value)}. Older events are deleted for good at the next cleanup.`}
          confirmLabel={`Keep ${days(shorter.days)}`}
          confirming={change.busy}
          onClose={() => setShorter(null)}
          onConfirm={() => void apply(shorter.days, shorter.restore)}
        />
      )}
    </>
  );
}
