'use client';

/** @tier 3 — settings-scoped. Pauses new runs of the whole install, and ends the pause. */

import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  FormField,
  Heading,
  Input,
  NativeSelect,
  Stack,
  Text,
} from '@keelgate/hades';
import { atWorkWords, pauseEnd } from '@keelgate/lib/run-pause';
import type { RunPause } from '@keelgate/shared/api';
import { runPauseChanged } from '../../../_components/run-pause-line';
import { endPause, fetchPause, startPause, type Result } from '../_services/settings-api';
import { HALVES, SettingRegion } from './setting-card';

const TITLE = 'Pause new runs';
const REFRESH_MS = 10_000;
const MAX_REASON = 200;
const LENGTHS = [
  { minutes: 30, label: '30 minutes' },
  { minutes: 60, label: '1 hour' },
  { minutes: 120, label: '2 hours' },
  { minutes: 240, label: '4 hours' },
  { minutes: 480, label: '8 hours' },
  { minutes: 1440, label: '24 hours' },
];
const DEFAULT_MINUTES = '120';

export function RunPauseCard({ editable }: { editable: boolean }) {
  const [pause, setPause] = useState<RunPause | null>(null);
  /** Why the last press changed nothing. */
  const [error, setError] = useState<string | null>(null);
  /** Why the pause could not be read. */
  const [unread, setUnread] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [reason, setReason] = useState('');
  const [minutes, setMinutes] = useState(DEFAULT_MINUTES);

  // The runs at work change while a person waits for them.
  useEffect(() => {
    let current = true;
    const read = () =>
      void fetchPause().then((res) => {
        if (!current) return;
        if (res.ok) setPause(res.data);
        setUnread(res.ok ? null : res.message);
      });
    read();
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') read();
    }, REFRESH_MS);
    return () => {
      current = false;
      window.clearInterval(timer);
    };
  }, []);

  async function change(act: () => Promise<Result<RunPause>>) {
    if (busy) return;
    setBusy(true);
    const res = await act();
    setBusy(false);
    setError(res.ok ? null : res.message);
    if (!res.ok) return;
    setPause(res.data);
    setReason('');
    runPauseChanged();
  }

  const on = pause?.paused === true && pause.ends_at !== undefined;
  const problem = error ?? unread;
  return (
    <SettingRegion title={TITLE}>
      <Stack style={HALVES}>
        <Stack gap="snug" minWidth="none" maxWidth="prose">
          <Heading variant="subsection" level={2}>
            {TITLE}
          </Heading>
          <Text size="supporting" color="muted">
            For a quiet moment before a deployment. Runs at work go on, and new ones wait in the
            queue. The pause ends by itself.
          </Text>
        </Stack>
        <Stack gap="comfortable" minWidth="none">
          {on && (
            <Stack gap="tight" role="status" style={{ overflowWrap: 'anywhere' }}>
              <Text weight="emphasis">
                {`Paused until ${pauseEnd(pause.ends_at ?? '')}: ${pause.reason ?? ''}`}
              </Text>
              {pause.runs_at_work !== undefined && (
                <Text size="supporting" color="muted">
                  {atWorkWords(pause.runs_at_work)}
                </Text>
              )}
            </Stack>
          )}
          {!on && pause && !editable && <Text size="supporting">New runs are not paused.</Text>}
          {pause && !on && editable && (
            <Stack gap="comfortable" maxWidth="prose">
              <FormField label="Reason" hint="Everybody who is signed in can read it.">
                <Input
                  value={reason}
                  maxLength={MAX_REASON}
                  placeholder="Deployment of version 1.4"
                  onChange={(e) => setReason(e.target.value)}
                />
              </FormField>
              <FormField label="For">
                <NativeSelect value={minutes} onChange={(e) => setMinutes(e.target.value)}>
                  {LENGTHS.map((l) => (
                    <option key={l.minutes} value={String(l.minutes)}>
                      {l.label}
                    </option>
                  ))}
                </NativeSelect>
              </FormField>
            </Stack>
          )}
          {problem && <Alert variant="error">{problem}</Alert>}
          {pause && editable && (
            <Stack direction="horizontal">
              {on ? (
                <Button size="sm" disabled={busy} onClick={() => void change(endPause)}>
                  End the pause
                </Button>
              ) : (
                <Button
                  size="sm"
                  disabled={busy || reason.trim() === ''}
                  onClick={() => void change(() => startPause(reason, Number(minutes)))}
                >
                  Pause new runs
                </Button>
              )}
            </Stack>
          )}
        </Stack>
      </Stack>
    </SettingRegion>
  );
}
