'use client';

/** @tier 3 — settings-scoped. The default and the largest size of an environment. */

import { useState } from 'react';
import { Button, FormField, Grid, Input, Stack } from '@keelgate/hades';
import type { EnvironmentSize, EnvironmentSizes, SizesSetting } from '../_types';
import { SettingCard } from './setting-card';
import { useSettingChange } from './use-setting-change';

const BOUNDS = [
  { bound: 'default', word: 'Default' },
  { bound: 'max', word: 'Largest' },
] as const;

const DIMENSIONS = [
  { dimension: 'cpu', word: 'CPU' },
  { dimension: 'memory', word: 'memory' },
  { dimension: 'disk', word: 'disk' },
] as const;

const sizeWords = (s: EnvironmentSize) => `${s.cpu} CPU, ${s.memory} memory, ${s.disk} disk`;

const same = (a: EnvironmentSizes, b: EnvironmentSizes) => JSON.stringify(a) === JSON.stringify(b);

export interface SizesCardProps {
  setting: SizesSetting;
  editable: boolean;
  onChanged: () => void;
}

export function SizesCard({ setting, editable, onChanged }: SizesCardProps) {
  const [draft, setDraft] = useState<EnvironmentSizes | null>(null);
  const change = useSettingChange('environment_sizes', onChanged, () => setDraft(null));
  const value = draft ?? setting.value;
  const canChange = editable && setting.source !== 'file';
  const complete = BOUNDS.every(({ bound }) =>
    DIMENSIONS.every(({ dimension }) => value[bound][dimension].trim() !== ''),
  );
  const ready = draft !== null && complete && !same(draft, setting.value);

  async function save() {
    if (ready && (await change.save(value, setting.version))) setDraft(null);
  }

  return (
    <SettingCard
      title="Environment sizes"
      description="A new environment gets the default size and cannot be larger than the largest one. An existing environment over it has to be made smaller when it is next saved."
      setting={setting}
      defaultText={sizeWords(setting.default.default)}
      error={change.error}
      saved={change.saved}
      actions={
        canChange && (
          <>
            <Button size="sm" disabled={!ready || change.busy} onClick={() => void save()}>
              Save sizes
            </Button>
            {setting.source === 'console' && (
              <Button
                variant="ghost"
                size="sm"
                disabled={change.busy}
                onClick={() => {
                  setDraft(null);
                  void change.restore();
                }}
              >
                Restore default sizes
              </Button>
            )}
          </>
        )
      }
    >
      <Stack gap="cozy" maxWidth="prose">
        {BOUNDS.map(({ bound, word }) => (
          <Grid key={bound} cols={3} gap="cozy">
            {DIMENSIONS.map(({ dimension, word: of }) => (
              <FormField key={dimension} label={`${word} ${of}`}>
                <Input
                  mono
                  value={value[bound][dimension]}
                  readOnly={!canChange}
                  onChange={(e) => {
                    setDraft({
                      ...value,
                      [bound]: { ...value[bound], [dimension]: e.target.value },
                    });
                    change.clear();
                  }}
                />
              </FormField>
            ))}
          </Grid>
        ))}
      </Stack>
    </SettingCard>
  );
}
