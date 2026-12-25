'use client';

/** @tier 2 — keelgate-domain-aware: per-connection action grants as collapsible tri-state cards, with grant-time resource scoping for qualifier-capable adapters. Used by: agents builder, agents configuration, environments. */

import { useState } from 'react';
import {
  Button,
  Checkbox,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  SectionLabel,
  Grid,
  Icon,
  Input,
  RadioGroup,
  RadioGroupItem,
  Separator,
  Stack,
  Text,
} from '@keelgate/hades';
import type {
  ConnectionCatalogEntry,
  ConnectionQualifierEntry,
  Connector,
} from '@keelgate/shared/api';
import { adapterLabel } from './adapter-label';
import { useIntegrationSummaries } from './integration-mark';
import { OptionRow, rowPress } from './option-row';

/** Pluralizes a qualifier dimension name — deliberately dumb ("y" → "ies", else
 * append "s"), which covers the dimension in play: repository. */
const plural = (name: string) => (name.endsWith('y') ? `${name.slice(0, -1)}ies` : `${name}s`);

const countLabel = (n: number, name: string) => `${n} ${n === 1 ? name : plural(name)}`;

/**
 * Items an Integration owns first, each Integration's together, then the rest in their order.
 * Used by the connection and MCP pickers.
 */
export function ownedFirst<T extends { integration?: string }>(items: readonly T[]): T[] {
  const owned = items
    .filter((item) => item.integration)
    .sort((a, b) => (a.integration ?? '').localeCompare(b.integration ?? ''));
  return [...owned, ...items.filter((item) => !item.integration)];
}

/**
 * Compiled scope preview for one action row — mirrors Go agents.ConnectorScopes.
 * Unrestricted (no resources) or single-word actions stay unqualified; with
 * resources the action fragment splits at its last colon into category/verb and
 * the first resource's qualified form is shown, with a count for the rest.
 */
function actionScopePreview(connection: string, action: string, resources: string[]): string {
  const i = action.lastIndexOf(':');
  if (resources.length === 0 || i <= 0) {
    return `connection:${connection}:${action}`;
  }
  const category = action.slice(0, i);
  const verb = action.slice(i + 1);
  const first = `connection:${connection}:${category}:${resources[0]}:${verb}`;
  return resources.length === 1 ? first : `${first} +${resources.length - 1} more`;
}

/**
 * The resource scope block for a qualifier-capable connection: an all/selected
 * radio pair labeled from the adapter's qualifier dimension, and under
 * "Selected" a multiselect composed from existing Hades primitives, a Badge
 * chip per resource plus an Input for manual entry. The attachment is what
 * narrows an agent, so anything the upstream credential can reach is valid here.
 */
function ResourceScopeBlock({
  connection,
  qualifier,
  resources,
  onResourcesChange,
}: {
  connection: string;
  qualifier: ConnectionQualifierEntry;
  /** Undefined for all of them; a list, which may still be empty, for the selected ones. */
  resources: string[] | undefined;
  onResourcesChange: (resources: string[] | undefined) => void;
}) {
  const [draft, setDraft] = useState('');

  const selected = resources ?? [];
  const mode = resources ? 'selected' : 'all';
  const allResources = () => onResourcesChange(undefined);
  const selectResources = () => onResourcesChange(selected);
  const addDraft = () => {
    const v = draft.trim().toLowerCase();
    setDraft('');
    if (v && !selected.includes(v)) onResourcesChange([...selected, v]);
  };

  return (
    <Stack gap="cozy" paddingBlock="cozy" paddingInline="relaxed">
      <Stack gap="tight">
        <SectionLabel>Resource scope</SectionLabel>
        <Text as="span" size="micro" color="subtle">
          Which {plural(qualifier.name)} this connector may touch.
        </Text>
      </Stack>
      <RadioGroup
        value={mode}
        onValueChange={(v) => (v === 'all' ? allResources() : selectResources())}
        aria-label={`${connection} resource scope`}
      >
        <Grid cols={{ base: 1, sm: 2 }} gap="snug">
          <OptionRow
            title={`All ${plural(qualifier.name)}`}
            detail={`Everything the connection reaches, including ${plural(qualifier.name)} added later`}
            selected={mode === 'all'}
            onSelect={allResources}
            control={<RadioGroupItem value="all" aria-label={`All ${plural(qualifier.name)}`} />}
          />
          <OptionRow
            title={`Selected ${plural(qualifier.name)}`}
            detail={`Only the ${plural(qualifier.name)} you pick below`}
            selected={mode === 'selected'}
            onSelect={selectResources}
            control={
              <RadioGroupItem value="selected" aria-label={`Selected ${plural(qualifier.name)}`} />
            }
          />
        </Grid>
      </RadioGroup>
      {mode === 'selected' && (
        <Stack gap="snug">
          {selected.length > 0 && (
            <Stack direction="horizontal" align="center" gap="tight" wrap>
              {selected.map((r) => (
                <Button
                  key={r}
                  variant="outline"
                  size="xs"
                  onClick={() => onResourcesChange(selected.filter((x) => x !== r))}
                  aria-label={`Remove ${qualifier.name} ${r}`}
                >
                  <Text as="span" size="micro" mono>
                    {r}
                  </Text>
                  <Icon name="close" size="xs" color="muted" />
                </Button>
              ))}
            </Stack>
          )}
          <Stack direction="horizontal" align="center" gap="snug">
            <Stack maxWidth="card" grow>
              <Input
                compact
                mono
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    addDraft();
                  }
                }}
                onBlur={addDraft}
                placeholder={`Add a ${qualifier.name}…`}
                aria-label={`Add a ${qualifier.name} to ${connection}`}
              />
            </Stack>
            <Text as="span" size="micro" color="subtle">
              Enter to add
            </Text>
          </Stack>
          {selected.length === 0 && (
            <Text size="caption" color="status-error">
              Add at least one {qualifier.name}.
            </Text>
          )}
        </Stack>
      )}
    </Stack>
  );
}

/**
 * What is granted and exists no longer. Its card is gone with it, so without this nobody could see
 * the grant or take it away, and each save would store it again.
 */
function GoneConnections({ names, onRemove }: { names: string[]; onRemove: () => void }) {
  if (names.length === 0) return null;
  const one = names.length === 1;
  return (
    <Stack gap="snug" align="start">
      <Text size="supporting" color="muted">
        {one
          ? '1 granted connection no longer exists.'
          : `${names.length} granted connections no longer exist.`}
      </Text>
      <Stack gap="tight">
        {names.map((name) => (
          <Text key={name} size="caption" mono color="muted" style={{ overflowWrap: 'anywhere' }}>
            {name}
          </Text>
        ))}
      </Stack>
      <Button variant="outline" size="sm" onClick={onRemove}>
        {one ? 'Remove it' : 'Remove them'}
      </Button>
    </Stack>
  );
}

/** `available` is the loaded list. Without one, render nothing: every grant would read as gone. */
export function ConnectionCards({
  available,
  value,
  onChange,
}: {
  available: ConnectionCatalogEntry[];
  value: Connector[];
  onChange: (connectors: Connector[]) => void;
}) {
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  // Resource picks made before any action is selected. A connector with zero
  // actions is not emitted (it grants nothing), so its resources have nowhere
  // to persist yet — hold them here so the picker works before the actions are
  // chosen, and fold them into the connector the moment an action turns on.
  const [pendingResources, setPendingResources] = useState<Record<string, string[] | undefined>>(
    {},
  );
  const integrations = useIntegrationSummaries();

  const connectorFor = (name: string): Connector | undefined =>
    value.find((c) => c.connection === name);
  const resourcesFor = (name: string): string[] | undefined => {
    const connector = connectorFor(name);
    return connector ? connector.resources : pendingResources[name];
  };
  const emit = (name: string, actions: string[], resources: string[] | undefined) => {
    const others = value.filter((c) => c.connection !== name);
    if (actions.length === 0) {
      // Ticking an action again gives back the same repositories, not all of them.
      setPendingResources((prev) => ({ ...prev, [name]: resources }));
      onChange(others);
      return;
    }
    const next: Connector = { connection: name, actions };
    // An empty list stays in the form, so that it can refuse to save it.
    if (resources) next.resources = resources;
    onChange([...others, next]);
  };
  const setConnectorActions = (name: string, actions: string[]) =>
    emit(name, actions, resourcesFor(name));
  const setConnectorResources = (name: string, resources: string[] | undefined) => {
    setPendingResources((prev) => ({ ...prev, [name]: resources }));
    const current = connectorFor(name);
    if (current) {
      emit(name, current.actions, resources);
    }
  };

  const exists = (c: Connector) => available.some((conn) => conn.name === c.connection);
  const gone = (
    <GoneConnections
      names={[...new Set(value.filter((c) => !exists(c)).map((c) => c.connection))]}
      onRemove={() => onChange(value.filter(exists))}
    />
  );

  if (available.length === 0) {
    return (
      <Stack gap="snug">
        {gone}
        <Text size="caption" color="subtle">
          No connections are registered in this tenant yet.
        </Text>
      </Stack>
    );
  }

  return (
    <Stack gap="snug">
      {gone}
      {ownedFirst(available).map((conn) => {
        const connector = connectorFor(conn.name);
        const current = connector?.actions ?? [];
        const scope = resourcesFor(conn.name);
        const resources = scope ?? [];
        const on = current.length > 0;
        const whole = on && current.length === conn.actions.length;
        const isOpen = !!expanded[conn.name];
        const qualifier = conn.qualifier ?? null;
        const actionsSummary = whole
          ? `All ${conn.actions.length} actions`
          : `${current.length} of ${conn.actions.length} actions`;
        const summary = on
          ? resources.length > 0 && qualifier
            ? `${actionsSummary}, ${countLabel(resources.length, qualifier.name)}`
            : actionsSummary
          : '';
        return (
          <Collapsible
            key={conn.name}
            open={isOpen}
            onOpenChange={(next) => setExpanded((e) => ({ ...e, [conn.name]: next }))}
          >
            <OptionRow
              title={conn.name}
              detail={
                <Stack direction="horizontal" gap="snug" wrap>
                  {[
                    adapterLabel(conn.adapter),
                    conn.integration &&
                      `from ${integrations.get(conn.integration)?.displayName ?? conn.integration}`,
                  ]
                    .filter(Boolean)
                    .map((part) => (
                      <Text key={String(part)} as="span" size="caption" color="muted">
                        {part}
                      </Text>
                    ))}
                </Stack>
              }
              meta={summary || undefined}
              selected={on}
              onSelect={() => setConnectorActions(conn.name, whole ? [] : [...conn.actions])}
              control={
                <Checkbox
                  size="md"
                  checked={whole}
                  indeterminate={on && !whole}
                  onChange={(checked) =>
                    setConnectorActions(conn.name, checked ? [...conn.actions] : [])
                  }
                  aria-label={`Grant all ${conn.name} actions`}
                />
              }
              trailing={
                <CollapsibleTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={`${isOpen ? 'Collapse' : 'Expand'} ${conn.name} actions`}
                  >
                    <Icon name="chevron-down" rotate={isOpen ? 180 : 0} />
                  </Button>
                </CollapsibleTrigger>
              }
            >
              <CollapsibleContent>
                {qualifier && (
                  <Stack gap="none">
                    <Separator />
                    <ResourceScopeBlock
                      connection={conn.name}
                      qualifier={qualifier}
                      resources={scope}
                      onResourcesChange={(next) => setConnectorResources(conn.name, next)}
                    />
                  </Stack>
                )}
                {conn.actions.map((action) => {
                  const actionOn = current.includes(action);
                  const toggleAction = (checked: boolean) =>
                    setConnectorActions(
                      conn.name,
                      checked ? [...current, action] : current.filter((a) => a !== action),
                    );
                  return (
                    <Stack key={action} gap="none">
                      <Separator />
                      <Stack
                        direction="horizontal"
                        align="center"
                        gap="cozy"
                        padding="cozy"
                        paddingInline="relaxed"
                        onClick={rowPress(() => toggleAction(!actionOn))}
                        style={{ minHeight: 44, cursor: 'pointer' }}
                      >
                        <Checkbox
                          checked={actionOn}
                          onChange={toggleAction}
                          aria-label={`Grant ${conn.name} ${action}`}
                        />
                        <Stack gap="tight" grow minWidth="none">
                          <Text as="span" size="caption" mono weight="heavy">
                            {action}
                          </Text>
                          <Text as="span" size="micro" mono color="subtle" truncate>
                            {actionScopePreview(
                              conn.name,
                              action,
                              scope?.length === 0 && qualifier
                                ? [`<${qualifier.name}>`]
                                : resources,
                            )}
                          </Text>
                        </Stack>
                      </Stack>
                    </Stack>
                  );
                })}
                {on &&
                  conn.baseline.map((fragment) => (
                    <Stack key={`baseline-${fragment}`} gap="none">
                      <Separator />
                      <Stack
                        direction="horizontal"
                        align="center"
                        gap="cozy"
                        padding="cozy"
                        paddingInline="relaxed"
                      >
                        <Checkbox
                          checked
                          disabled
                          aria-label={`${conn.name} ${fragment} is added automatically`}
                        />
                        <Stack gap="tight" grow minWidth="none">
                          <Stack direction="horizontal" align="center" gap="cozy">
                            <Text as="span" size="caption" mono weight="heavy">
                              {fragment}
                            </Text>
                            <Text as="span" size="micro" color="subtle">
                              Added automatically
                            </Text>
                          </Stack>
                          <Text as="span" size="micro" mono color="subtle" truncate>
                            connection:{conn.name}:{fragment}
                          </Text>
                        </Stack>
                      </Stack>
                    </Stack>
                  ))}
              </CollapsibleContent>
            </OptionRow>
          </Collapsible>
        );
      })}
    </Stack>
  );
}
