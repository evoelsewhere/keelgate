'use client';

/**
 * @tier 3 — triggers-scoped. How long the payloads of deliveries are kept. A shorter time deletes
 * payloads for good.
 */
import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  CardContent,
  ConfirmDialog,
  FormField,
  Heading,
  Input,
  Stack,
  Text,
} from '@keelgate/hades';
import type { TriggerRetention } from '@keelgate/shared/api';
import { fetchRetention, saveRetention } from '../_services/triggers-api';

/** The bounds of the API: the platform's default is also the longest time. */
const MIN_DAYS = 1;
const MAX_DAYS = 30;

const days = (n: number) => (n === 1 ? '1 day' : `${n} days`);

export function PayloadRetention() {
  const [kept, setKept] = useState<TriggerRetention | null>(null);
  const [draft, setDraft] = useState<string | null>(null);
  /** The shorter time being confirmed. */
  const [shorter, setShorter] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    let current = true;
    void fetchRetention().then((res) => {
      if (!current) return;
      setKept(res.data);
      setError(res.error);
    });
    return () => {
      current = false;
    };
  }, []);

  const value = draft ?? (kept ? String(kept.payload_days) : '');
  const entered = /^\d+$/.test(value.trim()) ? Number(value) : null;
  const valid = entered !== null && entered >= MIN_DAYS && entered <= MAX_DAYS;
  const ready = kept !== null && draft !== null && valid && entered !== kept.payload_days;

  async function apply(next: number) {
    setBusy(true);
    setError(null);
    const res = await saveRetention(next);
    setBusy(false);
    setShorter(null);
    if (res.error !== null) {
      setError(res.error);
      return;
    }
    setKept(res.data);
    setDraft(null);
    setSaved(true);
  }

  return (
    <Card column role="region" aria-label="Days payloads are kept">
      <CardContent padded>
        <Stack gap="comfortable">
          <Stack gap="tight">
            <Heading variant="subsection" level={2}>
              Days payloads are kept
            </Heading>
            <Text size="supporting" color="muted">
              The payload of an older delivery is deleted. The record of the delivery stays.
            </Text>
          </Stack>
          {kept !== null && (
            <Stack maxWidth="prose">
              <FormField
                label="Days"
                hint={`From ${MIN_DAYS} to ${MAX_DAYS}.${kept.is_default ? ' The default is in use.' : ''}`}
                {...(!valid && { error: `Enter a whole number from ${MIN_DAYS} to ${MAX_DAYS}.` })}
              >
                <Input
                  type="number"
                  inputMode="numeric"
                  min={MIN_DAYS}
                  max={MAX_DAYS}
                  value={value}
                  onChange={(e) => {
                    setDraft(e.target.value);
                    setError(null);
                    setSaved(false);
                  }}
                />
              </FormField>
            </Stack>
          )}
          {error && <Alert variant="error">{error}</Alert>}
          {kept !== null && (
            <Stack direction="horizontal" align="center" gap="snug" wrap>
              <Button
                size="sm"
                disabled={!ready || busy}
                onClick={() => {
                  if (!ready) return;
                  if (entered < kept.payload_days) setShorter(entered);
                  else void apply(entered);
                }}
              >
                Save days
              </Button>
              <Text as="span" size="caption" color="muted" role="status">
                {saved ? 'Saved.' : ''}
              </Text>
            </Stack>
          )}
        </Stack>
      </CardContent>
      {shorter !== null && kept !== null && (
        <ConfirmDialog
          open
          title="Delete older payloads?"
          description={`Only the payloads of the last ${days(shorter)} remain, instead of ${days(kept.payload_days)}. Older payloads are deleted for good at the next cleanup.`}
          confirmLabel={`Keep ${days(shorter)}`}
          confirming={busy}
          onClose={() => setShorter(null)}
          onConfirm={() => void apply(shorter)}
        />
      )}
    </Card>
  );
}
