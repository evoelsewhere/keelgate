'use client';

/** @tier 3 — settings-scoped. The default and the largest size of an environment. */

import { useEffect, useState } from 'react';
import { Button, Checkbox, FormField, Grid, Input, Stack, Text } from '@keelgate/hades';
import type { EnvironmentSizeReport } from '@keelgate/shared/api';
import { fetchSizeReport } from '../_services/settings-api';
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

type Dimension = (typeof DIMENSIONS)[number]['dimension'];

const GIB = 2 ** 30;

/** What an automatic largest size stands for on this server, or nothing while that is not known. */
function automaticNow(dimension: Dimension, report: EnvironmentSizeReport | null): string {
  if (!report) return '';
  // What is saved as automatic is answered as the size in force.
  if (report.automatic[dimension]) return report.max[dimension];
  const { server } = report;
  if (!server.known) return '';
  if (dimension === 'cpu') return `${server.cpus}`;
  if (dimension === 'memory') {
    const bytes = server.agent_memory_bytes - server.agent_container_bytes;
    return bytes > 0 ? `${Math.floor((bytes / GIB) * 10) / 10}Gi` : '';
  }
  return '';
}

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
  const [report, setReport] = useState<EnvironmentSizeReport | null>(null);
  // Read again after a save: the answer follows what is saved.
  useEffect(() => {
    let current = true;
    void fetchSizeReport().then((res) => {
      if (current && res.ok) setReport(res.data);
    });
    return () => {
      current = false;
    };
  }, [setting.version]);
  const canChange = editable && setting.source !== 'file';
  // The default names a size. A largest size left empty is automatic.
  const complete = DIMENSIONS.every(({ dimension }) => value.default[dimension].trim() !== '');
  // Which largest sizes are automatic is the empty ones, so what was typed comes back on unticking.
  const [typed, setTyped] = useState<Partial<EnvironmentSize>>({});

  const set = (bound: keyof EnvironmentSizes, dimension: Dimension, next: string) => {
    setDraft({ ...value, [bound]: { ...value[bound], [dimension]: next } });
    change.clear();
  };
  const toggleAutomatic = (dimension: Dimension, on: boolean) => {
    if (on) setTyped((t) => ({ ...t, [dimension]: value.max[dimension] }));
    set(
      'max',
      dimension,
      on ? '' : typed[dimension] || automaticNow(dimension, report) || value.default[dimension],
    );
  };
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
          <Grid key={bound} cols={{ base: 1, sm: 3 }} gap="cozy">
            {DIMENSIONS.map(({ dimension, word: of }) => {
              const automatic = bound === 'max' && value.max[dimension] === '';
              const now = automaticNow(dimension, report);
              return (
                <Stack key={dimension} gap="tight">
                  <FormField id={`sizes-${bound}-${dimension}`} label={`${word} ${of}`}>
                    <Input
                      id={`sizes-${bound}-${dimension}`}
                      mono
                      value={value[bound][dimension]}
                      placeholder={automatic ? now || 'Automatic' : undefined}
                      readOnly={!canChange}
                      disabled={automatic}
                      onChange={(e) => set(bound, dimension, e.target.value)}
                    />
                  </FormField>
                  {bound === 'max' && (
                    <Stack direction="horizontal" align="center" gap="tight">
                      <Checkbox
                        id={`sizes-automatic-${dimension}`}
                        checked={automatic}
                        disabled={!canChange}
                        onChange={() => toggleAutomatic(dimension, !automatic)}
                        aria-label={`Automatic largest ${of}`}
                      />
                      <Text as="span" size="caption" color="muted">
                        Automatic
                      </Text>
                    </Stack>
                  )}
                </Stack>
              );
            })}
          </Grid>
        ))}
        <Text size="caption" color="muted">
          Automatic follows the server: all its CPUs, and the memory it has for agents less the
          agent&apos;s own container.
        </Text>
      </Stack>
    </SettingCard>
  );
}
