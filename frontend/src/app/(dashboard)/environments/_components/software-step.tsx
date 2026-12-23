'use client';

/**
 * @tier 3 — environments-scoped. The wizard's Software step: the catalogue by group, one row for
 * each entry, and beside it what is chosen, what that adds and what the agent is told.
 */

import { useState } from 'react';
import NextLink from 'next/link';
import {
  Anchor,
  Button,
  Checkbox,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Input,
  NativeSelect,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import { rowPress } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import type { SoftwareCatalog, SoftwareEntry, SoftwareSelection } from '@keelgate/shared/api';
import {
  blocked,
  change,
  clash,
  downloadMb,
  downloadTotal,
  entryOf,
  formatDownload,
  grouped,
  groupIcon,
  isOnHost,
  memoryOf,
  resolve,
  runsVersion,
  selectionProblem,
  softwareBytes,
  toggle,
  usedLabels,
} from '../_lib/software-rules';
import { formatBytes } from './environment-size';
import { AgentGuide } from './agent-guide';

/** The search and the folding of groups show from this many entries. */
const SEARCH_FROM = 6;

const HAIRLINE = '1px solid var(--color-border-subtle)';
const ROW_WRAP = { columnGap: 12, rowGap: 6 } as const;

export interface SoftwareStepProps {
  catalog: SoftwareCatalog;
  value: SoftwareSelection[];
  onChange: (next: SoftwareSelection[]) => void;
  /** Versions the saved environment names and the catalogue no longer has, by entry. */
  retired: Record<string, string>;
  /** Whether the person may change platform settings, and so gets a link to them. */
  mayChangeSettings: boolean;
  /** What the agent is told, and whether it is the server's own text. */
  guide: { text: string; saved: boolean };
}

/** Why an entry cannot be chosen, with the way out for someone who has one. */
function Reason({
  entry,
  text,
  mayChangeSettings,
}: {
  entry: SoftwareEntry;
  text: string;
  mayChangeSettings: boolean;
}) {
  const why = blocked(entry);
  return (
    <Stack direction="horizontal" align="start" gap="tight" minWidth="none">
      <Icon name="alert-circle" size="2xs" color="subtle" label="" />
      <Text as="span" size="caption" color="muted">
        {why === 'off' && 'Turned off by an administrator. '}
        {why === 'terms' && 'An administrator has to accept its terms first. '}
        {why === null && `${text} `}
        {why === 'terms' && (
          // The address comes from the catalogue, so it is not in the console's own list of links.
          <Anchor href={entry.terms} target="_blank" rel="noopener noreferrer" size="sm">
            Read the terms
          </Anchor>
        )}
        {why === 'terms' && mayChangeSettings && ' · '}
        {why !== null && mayChangeSettings && (
          <Anchor asChild size="sm">
            <NextLink href={APP_ROUTES.platformSettings} target="_blank">
              Platform settings
            </NextLink>
          </Anchor>
        )}
      </Text>
    </Stack>
  );
}

function EntryRow({
  entry,
  catalog,
  value,
  onChange,
  retired,
  mayChangeSettings,
}: Omit<SoftwareStepProps, 'guide'> & { entry: SoftwareEntry }) {
  const selection = value.find((s) => s.name === entry.name);
  const chosen = selection !== undefined;
  const version = selection ? runsVersion(selection, entry) : entry.default_version;
  const conflict = clash(entry, value, catalog);
  const why = blocked(entry);
  // What is chosen can always be taken away.
  const disabled = !chosen && (why !== null || conflict !== null);
  const problem = why !== null ? '' : conflict;
  const broughtBy = resolve(value, catalog).find((i) => i.entry.name === entry.name && i.implicit);
  const bringer =
    broughtBy &&
    catalog.software.find(
      (e) => e.uses.includes(entry.name) && value.some((s) => s.name === e.name),
    );
  const memory = memoryOf(selection ?? { name: entry.name }, entry);
  const download = downloadMb(entry, version);
  const press = () => onChange(toggle(value, entry));
  return (
    <Stack
      direction="horizontal"
      align="start"
      gap="cozy"
      paddingBlock="snug"
      paddingInline="snug"
      data-entry={entry.name}
      data-selected={chosen}
      {...(!disabled && { onClick: rowPress(press) })}
      style={{
        borderRadius: 'var(--radius-md)',
        ...(chosen && { background: 'var(--color-surface-overlay)' }),
        ...(!disabled && { cursor: 'pointer' }),
      }}
    >
      <Stack paddingTop="tight">
        <Checkbox checked={chosen} disabled={disabled} onChange={press} aria-label={entry.label} />
      </Stack>
      <Stack paddingTop="tight">
        <Icon name={groupIcon(entry)} size="xs" color="subtle" label="" />
      </Stack>
      <Stack direction="horizontal" align="start" wrap grow minWidth="none" style={ROW_WRAP}>
        <Stack gap="tight" minWidth="none" style={{ flex: '1 1 13rem' }}>
          <Stack direction="horizontal" align="baseline" gap="snug" wrap>
            <Text
              as="span"
              size="supporting"
              weight="emphasis"
              {...(disabled && { color: 'muted' })}
            >
              {entry.versions.length > 1 ? entry.label : `${entry.label} ${version}`}
            </Text>
            {entry.kind === 'service' && (
              <Text as="span" size="micro" color="subtle">
                service
              </Text>
            )}
          </Stack>
          <Text size="caption" color="muted">
            {entry.description}
          </Text>
          {entry.uses.length > 0 && (
            <Text size="caption" color="subtle">
              Comes with {usedLabels(entry, catalog)}
            </Text>
          )}
          {bringer && !chosen && (
            <Text size="caption" color="subtle">
              Already comes with {bringer.label}
            </Text>
          )}
          {retired[entry.name] && chosen && (
            <Text size="caption" color="muted">
              Version {retired[entry.name]} is no longer offered. Saving uses {version}.
            </Text>
          )}
          {(why !== null || conflict !== null) && (
            <Reason entry={entry} text={problem ?? ''} mayChangeSettings={mayChangeSettings} />
          )}
        </Stack>
        {/* One column at the end, so that versions and figures line up down the list. */}
        <Stack direction="horizontal" align="center" gap="snug" style={{ marginLeft: 'auto' }}>
          <Stack gap="none" align="end">
            {memory > 0 && (
              <Text as="span" size="caption" color="muted" tabular>
                +{formatBytes(memory)}
              </Text>
            )}
            {(download > 0 || isOnHost(entry, version)) && (
              <Text as="span" size="micro" color="subtle" tabular>
                {download > 0 ? `${formatDownload(download)} download` : 'on the server'}
              </Text>
            )}
          </Stack>
          <Stack onClick={(e: React.MouseEvent) => e.stopPropagation()} style={{ width: '5.5rem' }}>
            {entry.versions.length > 1 ? (
              <NativeSelect
                aria-label={`${entry.label} version`}
                value={version}
                disabled={disabled}
                onChange={(e) => onChange(change(value, entry.name, { version: e.target.value }))}
              >
                {entry.versions.map((v) => (
                  <option key={v.version} value={v.version}>
                    {v.version}
                  </option>
                ))}
              </NativeSelect>
            ) : null}
          </Stack>
        </Stack>
      </Stack>
    </Stack>
  );
}

function Summary({
  catalog,
  value,
  onChange,
  guide,
}: Pick<SoftwareStepProps, 'catalog' | 'value' | 'onChange' | 'guide'>) {
  const memory = softwareBytes(value, catalog);
  const download = downloadTotal(value, catalog);
  return (
    <Stack
      asChild
      gap="cozy"
      style={{
        flex: '1 1 16rem',
        minWidth: 0,
        alignSelf: 'flex-start',
        position: 'sticky',
        top: 0,
      }}
    >
      <aside aria-label="Chosen software">
        <Stack gap="tight">
          <SectionLabel>In this environment</SectionLabel>
          <Stack gap="none" role="status">
            <Text size="supporting" weight="emphasis">
              {value.length === 0 ? 'No software yet.' : `+${formatBytes(memory)} of memory`}
            </Text>
            {download > 0 && (
              <Text size="caption" color="muted">
                {formatDownload(download)} to download on first use
              </Text>
            )}
          </Stack>
        </Stack>
        {value.length > 0 && (
          <Stack gap="none">
            {value.map((s) => {
              const entry = entryOf(catalog, s.name);
              const label = entry ? `${entry.label} ${runsVersion(s, entry)}` : s.name;
              const problem = selectionProblem(s, value, catalog);
              return (
                <Stack key={s.name} gap="none" style={{ borderBottom: HAIRLINE }}>
                  <Stack direction="horizontal" align="center" gap="snug" paddingBlock="tight">
                    <Stack grow minWidth="none">
                      <Text as="span" size="caption" weight="emphasis" truncate title={label}>
                        {label}
                      </Text>
                    </Stack>
                    {entry && entry.kind === 'service' && (
                      <Text as="span" size="caption" color="subtle" tabular>
                        {formatBytes(memoryOf(s, entry))}
                      </Text>
                    )}
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`Remove ${entry?.label ?? s.name}`}
                      onClick={() => onChange(value.filter((v) => v.name !== s.name))}
                    >
                      <Icon name="close" size="2xs" />
                    </Button>
                  </Stack>
                  {problem && (
                    <Stack paddingBottom="tight">
                      <Text size="caption" color="muted" role="alert">
                        {problem}
                      </Text>
                    </Stack>
                  )}
                </Stack>
              );
            })}
          </Stack>
        )}
        {guide.text && (
          <Stack gap="tight">
            <SectionLabel>What the agent is told</SectionLabel>
            <AgentGuide text={guide.text} />
            <Text size="micro" color="subtle">
              {guide.saved
                ? 'As saved. Passwords are made up for each sandbox.'
                : 'A preview. The values of variables show after you save.'}
            </Text>
          </Stack>
        )}
      </aside>
    </Stack>
  );
}

/** One group of the catalogue. Folded, its header names what is chosen, or what it holds. */
function Group({
  group,
  open,
  onOpenChange,
  ...row
}: Omit<SoftwareStepProps, 'guide'> & {
  group: ReturnType<typeof grouped>[number];
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const chosen = group.entries.filter((e) => row.value.some((s) => s.name === e.name));
  const words = (chosen.length > 0 ? chosen : group.entries).map((e) => e.label).join(', ');
  return (
    <Collapsible open={open} onOpenChange={onOpenChange}>
      <Stack gap="tight" role="group" aria-label={group.label} style={{ borderBottom: HAIRLINE }}>
        <CollapsibleTrigger asChild>
          <Button variant="ghost" size="tile" fullWidth>
            <Stack direction="horizontal" align="center" gap="cozy" grow minWidth="none">
              <Icon name={open ? 'chevron-down' : 'chevron-right'} size="2xs" label="" />
              <Icon name={groupIcon(group.entries[0]!)} size="xs" color="subtle" label="" />
              <Stack gap="none" grow minWidth="none" align="start">
                <Text as="span" size="supporting" weight="emphasis">
                  {group.label}
                </Text>
                {!open && (
                  <Text
                    as="span"
                    size="caption"
                    color={chosen.length > 0 ? 'foreground' : 'subtle'}
                    truncate
                    style={{ maxWidth: '100%' }}
                  >
                    {words}
                  </Text>
                )}
              </Stack>
              <Text as="span" size="caption" color="subtle" tabular>
                {chosen.length > 0
                  ? `${chosen.length} of ${group.entries.length}`
                  : group.entries.length}
              </Text>
            </Stack>
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <Stack gap="tight" paddingBottom="snug">
            {group.entries.map((entry) => (
              <EntryRow key={entry.name} entry={entry} {...row} />
            ))}
          </Stack>
        </CollapsibleContent>
      </Stack>
    </Collapsible>
  );
}

export function SoftwareStep(props: SoftwareStepProps) {
  const { catalog, value, onChange, guide } = props;
  const [query, setQuery] = useState('');
  const groups = grouped(catalog, query);
  const long = catalog.software.length >= SEARCH_FROM;
  // Open at first: the groups with something chosen, or the first one. A search opens every match.
  const [opened, setOpened] = useState<Record<string, boolean>>(() => {
    const all = grouped(catalog, '');
    const holding = all.filter((g) => g.entries.some((e) => value.some((s) => s.name === e.name)));
    return Object.fromEntries(
      (holding.length > 0 ? holding : all.slice(0, 1)).map((g) => [g.group, true]),
    );
  });
  const searching = query.trim() !== '';

  return (
    <Stack direction="horizontal" align="start" wrap style={{ gap: '2rem' }}>
      <Stack gap="comfortable" style={{ flex: '999 1 24rem', minWidth: 0 }}>
        {long && (
          <Input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search software"
            aria-label="Search software"
            startAdornment={<Icon name="search" size="2xs" label="" />}
          />
        )}
        <Stack gap="none">
          {groups.map((group) => (
            <Group
              key={group.group}
              {...props}
              group={group}
              open={!long || searching || (opened[group.group] ?? false)}
              onOpenChange={(open) => setOpened((o) => ({ ...o, [group.group]: open }))}
            />
          ))}
        </Stack>
        {groups.length === 0 && (
          <Text size="caption" color="muted">
            No software matches.
          </Text>
        )}
      </Stack>
      <Summary catalog={catalog} value={value} onChange={onChange} guide={guide} />
    </Stack>
  );
}
