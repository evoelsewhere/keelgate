'use client';

/**
 * @tier 3 — settings-scoped. For how many days after its end a run keeps its messages and events. Off keeps
 * them for good, and turning it on deletes those of every older run.
 */

import { useState } from 'react';
import {
  Button,
  Checkbox,
  ConfirmDialog,
  FormField,
  Input,
  Stack,
  ToggleRow,
} from '@keelgate/hades';
import { fmtDate, localTimeZone } from '@keelgate/utils/format';
import type { RunRecordSetting } from '../_types';
import { SettingCard } from './setting-card';
import { useSettingChange } from './use-setting-change';

const MIN_DAYS = 7;
const MAX_DAYS = 3650;
/** What the field starts with when the deletion is turned on. */
const FIRST_DAYS = 90;
const DAY_MS = 24 * 60 * 60 * 1000;

export interface RunRecordCardProps {
  setting: RunRecordSetting;
  editable: boolean;
  onChanged: () => void;
}

export function RunRecordCard({ setting, editable, onChanged }: RunRecordCardProps) {
  const [draft, setDraft] = useState<{ on: boolean; days: string } | null>(null);
  /** The days being confirmed, and the day before which a run must have ended to lose its record. */
  const [asked, setAsked] = useState<{ days: number; before: string } | null>(null);
  const change = useSettingChange('run_record_days', onChanged, () => setDraft(null));
  const { on, days } = draft ?? {
    on: setting.value > 0,
    days: String(setting.value || FIRST_DAYS),
  };
  const canChange = editable && setting.source !== 'file';
  const entered = /^\d+$/.test(days.trim()) ? Number(days) : 0;
  const valid = !on || (entered >= MIN_DAYS && entered <= MAX_DAYS);
  const next = on ? entered : 0;
  const ready = valid && next !== setting.value;

  function edit(to: { on: boolean; days: string }) {
    setDraft(to);
    change.clear();
  }

  async function save() {
    const done = await change.save(next, setting.version);
    setAsked(null);
    if (done) setDraft(null);
  }

  function ask() {
    // Fewer days than now, or any at all where runs kept their record for good, deletes.
    if (next === 0 || (setting.value > 0 && next > setting.value)) return void save();
    change.clear();
    const before = new Date(Date.now() - next * DAY_MS).toISOString();
    setAsked({ days: next, before: fmtDate(before, localTimeZone()) });
  }

  return (
    <>
      <SettingCard
        title="Messages and events of old runs"
        description="They hold what people wrote and what the agents read and did. A run without them keeps its first message, its summary, its cost and its grades. A run that was graded also keeps the copy of it that the grader read."
        setting={setting}
        defaultText="kept for good"
        error={change.error}
        saved={change.saved}
        actions={
          canChange && (
            <Button size="sm" disabled={!ready || change.busy} onClick={ask}>
              Save
            </Button>
          )
        }
      >
        <Stack gap="comfortable" maxWidth="prose">
          <ToggleRow
            htmlFor="run-records-delete"
            label="Delete them some days after a run ends"
            description="Off keeps them for good."
            control={
              <Checkbox
                id="run-records-delete"
                checked={on}
                disabled={!canChange}
                onChange={() => edit({ on: !on, days })}
              />
            }
          />
          {on && (
            <FormField
              label="Days after the end of a run"
              hint={`From ${MIN_DAYS} to ${MAX_DAYS.toLocaleString('en-US')}. A run that is still open is never touched.`}
              {...(!valid && { error: `Enter a whole number from ${MIN_DAYS} to ${MAX_DAYS}.` })}
            >
              <Input
                type="number"
                inputMode="numeric"
                min={MIN_DAYS}
                max={MAX_DAYS}
                value={days}
                readOnly={!canChange}
                onChange={(e) => edit({ on, days: e.target.value })}
              />
            </FormField>
          )}
        </Stack>
      </SettingCard>
      {asked && (
        <ConfirmDialog
          open
          size="md"
          title="Delete the messages and events of old runs?"
          description={`Within the hour, every run that ended before ${asked.before} loses its messages, tool calls and results, in every organization. From then on a run loses them ${asked.days} days after it ends. The copy that a grader read stays. This cannot be undone. Backups made before keep them until they are deleted themselves.`}
          confirmLabel={`Delete after ${asked.days} days`}
          confirming={change.busy}
          onClose={() => setAsked(null)}
          onConfirm={() => void save()}
        />
      )}
    </>
  );
}
