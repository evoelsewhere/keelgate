'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { useEffect, useRef, useState } from 'react';
import { Alert, Button, FactList, FormField, Input, Stack, Text, Textarea } from '@keelgate/hades';
import {
  readServiceAccount,
  WRONG_KEY_FILE,
  type ServiceAccount,
} from '../../_utils/cloud-providers';

/** A key file is about 2 KB. A far larger file is another file. */
const MAX_FILE_BYTES = 64 * 1024;

interface ServiceAccountFieldProps {
  label: string;
  value: string;
  onChange: (value: string, account: ServiceAccount | null) => void;
  error?: string | undefined;
}

/**
 * A service account key, chosen as a file or pasted. The browser reads it. Once
 * it is a key, the page shows whose it is and never the key itself.
 */
export function ServiceAccountField({ label, value, onChange, error }: ServiceAccountFieldProps) {
  const file = useRef<HTMLInputElement>(null);
  const [fileProblem, setFileProblem] = useState(false);
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  const account = readServiceAccount(value);

  async function read(chosen: File) {
    const text = chosen.size > MAX_FILE_BYTES ? '' : await chosen.text().catch(() => '');
    // Another provider may have been chosen while the file was read.
    if (!alive.current) return;
    const found = readServiceAccount(text);
    setFileProblem(!found);
    onChange(found ? text : '', found);
  }

  const problem = fileProblem || (value.trim() && !account) ? WRONG_KEY_FILE : error;

  return (
    <Stack gap="snug">
      {account ? (
        <Stack gap="snug" role="group" aria-label={label}>
          <Text size="supporting" weight="emphasis">
            {label}
          </Text>
          <FactList
            stacked
            facts={[
              { label: 'Project of the key', value: account.projectId || '—', mono: true },
              { label: 'Service account', value: account.clientEmail, mono: true },
            ]}
          />
          <Stack direction="horizontal">
            <Button type="button" variant="outline" size="sm" onClick={() => onChange('', null)}>
              Use another key
            </Button>
          </Stack>
        </Stack>
      ) : (
        <>
          <FormField
            label={label}
            hint="Paste the JSON key, or choose the file. It is stored encrypted and never shown again."
            {...(problem && { error: problem })}
          >
            <Textarea
              mono
              rows={4}
              autoComplete="off"
              spellCheck={false}
              value={value}
              onChange={(e) => {
                setFileProblem(false);
                onChange(e.target.value, readServiceAccount(e.target.value));
              }}
            />
          </FormField>
          <Stack direction="horizontal">
            <Button type="button" variant="outline" size="sm" onClick={() => file.current?.click()}>
              Choose a file
            </Button>
          </Stack>
        </>
      )}
      <Input
        ref={file}
        type="file"
        hidden
        accept=".json,application/json"
        aria-label={`${label}, file`}
        onChange={(e) => {
          const input = e.currentTarget;
          const chosen = input.files?.[0];
          // The same file can then be chosen again.
          if (chosen) void read(chosen).then(() => (input.value = ''));
        }}
      />
      {fileProblem && account && <Alert variant="error">{WRONG_KEY_FILE}</Alert>}
    </Stack>
  );
}
