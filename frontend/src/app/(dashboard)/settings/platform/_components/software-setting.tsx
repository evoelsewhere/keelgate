'use client';

/**
 * @tier 3 — settings-scoped. Which entries of the software catalogue environments may name: entries
 * turned off, and the terms an administrator accepts.
 */

import { useEffect, useState } from 'react';
import {
  Anchor,
  Button,
  Checkbox,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Grid,
  Icon,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import type { SoftwareCatalog, SoftwareEntry } from '@keelgate/shared/api';
import { fetchSoftwareCatalog } from '../_services/settings-api';
import type { AcceptedTermsSetting, DisabledSoftwareSetting } from '../_types';
import { SettingCard } from './setting-card';
import { useSettingChange } from './use-setting-change';

const GROUP_LABELS: Record<string, string> = {
  databases: 'Databases',
  search: 'Search and vectors',
  queues: 'Queues',
  'stand-ins': 'Stand-ins for outside systems',
  browsers: 'Browsers',
  languages: 'Languages',
  quality: 'Quality and security',
  infrastructure: 'Infrastructure',
  documents: 'Documents and media',
};

const sameNames = (a: string[], b: string[]) => [...a].sort().join() === [...b].sort().join();

const without = (names: string[], name: string) => names.filter((n) => n !== name);

function Choice({
  label,
  checked,
  disabled,
  onChange,
  children,
}: {
  label: string;
  checked: boolean;
  disabled: boolean;
  onChange: (checked: boolean) => void;
  children?: React.ReactNode;
}) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <Checkbox
        checked={checked}
        disabled={disabled}
        onChange={() => onChange(!checked)}
        aria-label={label}
      />
      {children ?? (
        <Text as="span" size="supporting" truncate title={label}>
          {label}
        </Text>
      )}
    </Stack>
  );
}

function Group({
  label,
  entries,
  off,
  canChange,
  onToggle,
}: {
  label: string;
  entries: SoftwareEntry[];
  off: string[];
  canChange: boolean;
  onToggle: (name: string, available: boolean) => void;
}) {
  const [open, setOpen] = useState(false);
  const turnedOff = entries.filter((e) => off.includes(e.name));
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <Stack gap="tight">
        <CollapsibleTrigger asChild>
          <Button variant="ghost" size="tile" fullWidth>
            <Stack direction="horizontal" align="center" gap="snug" grow minWidth="none">
              <Icon name={open ? 'chevron-down' : 'chevron-right'} size="2xs" label="" />
              <Stack grow minWidth="none" align="start">
                <Text as="span" size="supporting">
                  {label}
                </Text>
              </Stack>
              <Text as="span" size="caption" color={turnedOff.length > 0 ? 'muted' : 'subtle'}>
                {turnedOff.length > 0 ? `${turnedOff.length} off` : `${entries.length} on`}
              </Text>
            </Stack>
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <Stack paddingInline="comfortable" paddingBottom="snug">
            <Grid cols={{ base: 1, sm: 2, lg: 3 }} gap="snug">
              {entries.map((entry) => (
                <Choice
                  key={entry.name}
                  label={entry.label}
                  checked={!off.includes(entry.name)}
                  disabled={!canChange}
                  onChange={(on) => onToggle(entry.name, on)}
                />
              ))}
            </Grid>
          </Stack>
        </CollapsibleContent>
      </Stack>
    </Collapsible>
  );
}

export interface SoftwareCardProps {
  disabled: DisabledSoftwareSetting;
  terms: AcceptedTermsSetting;
  editable: boolean;
  onChanged: () => void;
}

export function SoftwareCard({ disabled, terms, editable, onChanged }: SoftwareCardProps) {
  const [catalog, setCatalog] = useState<SoftwareCatalog | null>(null);
  const [failed, setFailed] = useState<string | null>(null);
  const [offDraft, setOffDraft] = useState<string[] | null>(null);
  const [termsDraft, setTermsDraft] = useState<string[] | null>(null);
  const offChange = useSettingChange('disabled_software', onChanged, () => setOffDraft(null));
  const termsChange = useSettingChange('accepted_terms', onChanged, () => setTermsDraft(null));

  useEffect(() => {
    let current = true;
    void fetchSoftwareCatalog().then((res) => {
      if (!current) return;
      if (res.ok) setCatalog(res.data);
      else setFailed(res.message);
    });
    return () => {
      current = false;
    };
  }, []);

  const off = offDraft ?? disabled.value ?? [];
  const accepted = termsDraft ?? terms.value ?? [];
  const mayTurnOff = editable && disabled.source !== 'file';
  const mayAccept = editable && terms.source !== 'file';
  const offChanged = offDraft !== null && !sameNames(offDraft, disabled.value ?? []);
  const termsChanged = termsDraft !== null && !sameNames(termsDraft, terms.value ?? []);
  const busy = offChange.busy || termsChange.busy;
  const withTerms = catalog?.software.filter((e) => e.terms !== '') ?? [];

  // The setting names entries of the release: not the services of a team, and none a release dropped.
  const ofRelease = catalog?.software.filter((e) => !e.name.startsWith('custom/')) ?? [];

  async function save() {
    if (termsChanged && (await termsChange.save(accepted, terms.version))) setTermsDraft(null);
    if (
      offChanged &&
      (await offChange.save(
        off.filter((name) => ofRelease.some((e) => e.name === name)),
        disabled.version,
      ))
    )
      setOffDraft(null);
  }

  const toggleOff = (name: string, available: boolean) => {
    setOffDraft(available ? without(off, name) : [...off, name]);
    offChange.clear();
  };

  return (
    <SettingCard
      title="Software"
      description="What environments may start with. Turning an entry off stops new saves that name it. An environment that has it keeps running."
      setting={disabled}
      defaultText="everything on"
      error={offChange.error ?? termsChange.error}
      saved={offChange.saved || termsChange.saved}
      actions={
        (mayTurnOff || mayAccept) && (
          <>
            <Button
              size="sm"
              disabled={(!offChanged && !termsChanged) || busy}
              onClick={() => void save()}
            >
              Save software
            </Button>
            {mayTurnOff && disabled.source === 'console' && (
              <Button
                variant="ghost"
                size="sm"
                disabled={busy}
                onClick={() => {
                  setOffDraft(null);
                  void offChange.restore();
                }}
              >
                Turn everything on
              </Button>
            )}
          </>
        )
      }
    >
      {failed ? (
        <Text size="supporting" color="muted" role="alert">
          The software catalogue did not load. {failed}
        </Text>
      ) : !catalog ? (
        <Text size="supporting" color="muted" role="status">
          Loading the software catalogue.
        </Text>
      ) : (
        <Stack gap="comfortable">
          {withTerms.length > 0 && (
            <Stack gap="snug" role="group" aria-label="Terms">
              <SectionLabel>Terms to accept</SectionLabel>
              <Text size="caption" color="muted">
                These can be chosen once you accept their terms for this install.
              </Text>
              {withTerms.map((entry) => (
                <Choice
                  key={entry.name}
                  label={`Accept the terms of ${entry.label}`}
                  checked={accepted.includes(entry.name)}
                  disabled={!mayAccept}
                  onChange={(on) => {
                    setTermsDraft(on ? [...accepted, entry.name] : without(accepted, entry.name));
                    termsChange.clear();
                  }}
                >
                  <Text as="span" size="supporting">
                    I accept the terms of {entry.label}.{' '}
                    <Anchor href={entry.terms} target="_blank" rel="noopener noreferrer" size="sm">
                      Read them
                    </Anchor>
                  </Text>
                </Choice>
              ))}
            </Stack>
          )}
          <Stack gap="none" role="group" aria-label="Available software">
            {catalog.groups.map((group) => {
              const entries = ofRelease.filter((e) => e.group === group);
              return entries.length === 0 ? null : (
                <Group
                  key={group}
                  label={GROUP_LABELS[group] ?? group}
                  entries={entries}
                  off={off}
                  canChange={mayTurnOff}
                  onToggle={toggleOff}
                />
              );
            })}
          </Stack>
        </Stack>
      )}
    </SettingCard>
  );
}
