# App-level shared components

This document is the authoritative index of Tier 2 app-shared components: components that are keelgate-domain-aware, used by two or more distinct dashboard features, but not generic enough for Hades. All components import from `@keelgate/components`.

Before writing any UI boilerplate, check this list. If a component already covers the need, use it. If it almost covers the need, extend it via props rather than creating a new file.

---

## StatTile

**Import:** `import { StatTile } from '@keelgate/components'`

**When to use:** Show a dashboard metric with a breakdown, its reporting period and one related figure. The Agents and Catalogs pages use these tiles.

```tsx
interface StatTileProps {
  label: string;
  icon?: IconName;
  value: string;
  segments?: { label: string; value: number; text?: string }[];
  children?: React.ReactNode;
  period: string;
  trailing: string;
}
```

Pass a formatted `value`. The optional `icon` overrides the default for the metric. New labels default to the activity icon.

Each entry in `segments` supplies a label and a numeric value for the proportional bar. Set `text` for a formatted count in the legend. Pass children to replace the bar and legend with a chart or controls.

```tsx
<StatTile
  label="Completed runs"
  value="936"
  segments={[
    { label: 'completed', value: 936 },
    { label: 'failed', value: 64 },
  ]}
  period="Last 7 days"
  trailing="93.6% success"
/>
```

---

## StatusBadge

**Import:** `import { StatusBadge } from '@keelgate/components'`

**When to use:** Any place a resource's health/lifecycle state needs to be shown as a labelled badge with a status dot.

```tsx
type KeelgateStatus = 'healthy' | 'degraded' | 'error' | 'idle' | 'pending' | 'unknown';

interface StatusBadgeProps {
  status: KeelgateStatus;
  label?: string; // override auto-capitalised default
}
```

```tsx
<StatusBadge status="healthy" />
<StatusBadge status="degraded" label="Bundle stale" />
```

---

## ScopeChipList, ScopeChip and scopeColumnFilter

**Import:** `import { ScopeChip, ScopeChipList, scopeColumnFilter } from '@keelgate/components'`

**When to use:** Any place a keelgate scope string is shown. `ScopeChip` is one highlighted scope (truncating, with the full scope as its tooltip). `ScopeChipList` shows a list of them, collapsing the surplus into a "+N more" button that opens an overlay with every scope. `scopeColumnFilter` builds the searchable multi-select column filter for a scope column.

```tsx
interface ScopeChipListProps {
  scopes: readonly string[];
  max?: number; // chips shown before "+N more"; default 3
  maxRows?: number; // instead of a count: as many as fit in this many rows
}

// In a DataTable column:
{ id: 'scopes', header: 'Scopes', wrap: true, filter: scopeColumnFilter(rows, (r) => r.scopes),
  cell: (r) => <ScopeChipList scopes={r.scopes} maxRows={2} /> }
```

See [table-layout.md](../golden-paths/table-layout.md) for the sizing rules around these.

---

## ClampedList

**Import:** `import { ClampedList } from '@keelgate/components'`

**When to use:** A list in a cell that shows as many items as fit in `maxRows` rows, with the rest behind a "+N more" overlay. It is the layer under `ScopeChipList`: give it `items`, `getKey`, `renderItem` and a `noun` for the trigger's accessible name. Anything that follows the table layout golden path for a collection column can render through it.

```tsx
<ClampedList
  items={row.connectors}
  getKey={(c) => c.connection}
  renderItem={(c) => (
    <TruncatingBadge label={c.connection} variant="outline" textColor="foreground" />
  )}
  noun="connectors"
  maxRows={2}
/>
```

---

## PrincipalBadge

**Import:** `import { PrincipalBadge } from '@keelgate/components'`

**When to use:** Anywhere a principal's type (agent, human, PAT, service) is shown. One icon per type on the same neutral chip, so the type reads the same on every page without a colour that looks like a status. In a table give it its own column rather than placing it beside the name.

```tsx
{ id: 'type', header: 'Type', cell: (g) => <PrincipalBadge type={g.principal_type} /> }
```

---

## useClampedRows

**Import:** `import { useClampedRows } from '@keelgate/components'`

**When to use:** A wrapping list in a cell that should show as many items as fit in a fixed number of rows, then a "+N more" trigger. It is a hook, so the caller owns the markup: render every item, then a trigger element marked `data-clamp-trigger` with no children. The hook hides what does not fit and writes the trigger's text. See `ScopeChipList` and the connections `UsedByList` for both usages.

---

## ViewToggle

**Import:** `import { ViewToggle } from '@keelgate/components'`

**When to use:** Any result list that the user can show as cards or as a list. It is a `SegmentedControl` with two icon-only options and sets `aria-pressed` on the active one. The policy Grants and Roles tabs, the Agents page, the Integrations page's MCP servers tab and the Catalogs page use it.

```tsx
interface ViewToggleProps {
  viewMode: 'cards' | 'list';
  onToggle: (mode: 'cards' | 'list') => void;
}
```

```tsx
<ViewToggle viewMode={viewMode} onToggle={setViewMode} />
```

---

## PageHeader

**Import:** `import { PageHeader, type PageFact } from '@keelgate/components'`

**When to use:** At the top of every dashboard page, list or detail. It holds the page's only `h1`.

```tsx
interface PageHeaderProps {
  title: string;
  description?: ReactNode; // one sentence
  about?: ReactNode; // longer explanation, behind the "About <title>" button
  leading?: ReactNode; // avatar or mark, 40 px
  status?: ReactNode; // StatusBadge or ManagedInGitBadge
  facts?: PageFact[]; // { label, value, icon?, mono?, copy? }
  primaryAction?: ReactNode; // the one accent button
  actions?: ReactNode; // secondary actions
}
```

```tsx
<PageHeader
  title={agent.name}
  leading={<AgentAvatar slug={agent.slug} size={40} />}
  status={<StatusBadge status="healthy" label="Active" />}
  facts={[{ label: 'Agent ID', value: agent.id, mono: true, copy: agent.id }]}
  primaryAction={<Button>New run</Button>}
/>
```

---

## RecordList, RecordCardList and RecordCard

**Import:** `import { RecordCard, RecordCardList, RecordList } from '@keelgate/components'`

**When to use:** Where a table's columns no longer fit (`useFitsTable`). `RecordList` carries the table's search, filters and count; `RecordCardList` is the card alone, for a page with its own controls. A `RecordCard` is a flat row, so it always goes inside one of the two.

A row shows its name, a status or the figure that matters at the top right, and at most three facts. Give it `onClick` and `label` when it opens a record: the whole row is then the control, with a chevron.

```tsx
<RecordList
  data={rows}
  noun="agents"
  getRowKey={(row) => row.id}
  searchFn={matches}
  filtered={filter !== 'all'}
  onClearFilters={() => setFilter('all')}
  renderItem={(row) => (
    <RecordCard
      title={row.name}
      fields={[{ label: 'Active runs', value: row.runs }]}
      onClick={() => open(row)}
      label={`Open ${row.name}`}
    />
  )}
/>
```

---

## LocalTime, TimeAgo, useTimeZone and useNow

A date or "4m ago" in the time zone and by the clock of the reader. The server knows neither, so a
component that formats a date on its own can write another day than the browser does, and React
reports a hydration error. These render the first pass in UTC and at the time the server rendered the
page, then switch to the reader's own.

```tsx
<LocalTime at={role.created_at} />                       // Dec 23, 2026
<LocalTime at={row.created_at} format={fmtTime} />       // 01:30:00 AM
<TimeAgo at={event.time} />                              // 4m ago

// Where only a string fits, such as a title or a label:
const timeZone = useTimeZone();
const now = useNow();
<Progress label={`Resets ${fmtDate(resetsAt, timeZone)}`} … />
<Text title={formatRelativeTime(startedAt, now)}>…</Text>
```

A `RecordCard` styles and truncates a subtitle or a fact only when it is a string. Give it the string
from the hook, or wrap the component in the `Text` it should look like.

Never call `toLocaleString()`, `toLocaleDateString()` or `Date.now()` in what a component renders. The
date formats of `@keelgate/utils` write UTC when they get no time zone. A number takes `fmtNum`, or
`toLocaleString('en-US')` in Hades: the browser's own language would change the separators.

## RUN_STATE_DISPLAY

`RUN_STATE_DISPLAY` maps a run state to the status dot and label every run surface shows. A `pending` run reads Queued, `starting` reads Starting and `active` reads Running.

```tsx
import { RUN_STATE_DISPLAY } from '@keelgate/components';

const dot = RUN_STATE_DISPLAY[run.state];
<StatusDot status={dot.status} role="img" aria-label={dot.label} />;
```

---

## RunStateIcon

**Import:** `import { RunStateIcon } from '@keelgate/components'`

**When to use:** A run's state in a run row. It draws the state's icon in its status colour, spins while the run works, and labels it with the state from `RUN_STATE_DISPLAY`.

```tsx
<RunStateIcon state={run.state} />
```

---

## StarterMark

**Import:** `import { StarterMark } from '@keelgate/components'`

**When to use:** Who started a run, in a run row. A person shows as their initials and a trigger as its kind's icon. The tooltip names the starter, and the mark is focusable so a keyboard reaches it. `row` takes any run row with `createdBy`, `createdByName` and `startedByTrigger`.

```tsx
<StarterMark row={run} />
```

---

## BrandMark

**Import:** `import { Branded, BrandMark, brandIcon, ModelMark } from '@keelgate/components'`

The mark of a coding harness, a model provider or a model vendor. `name` takes the harness id, the provider (`bedrock:aus`) or the model family as the API spells it. The mark has no label, so it always stands beside the written name; `Branded` sets the two in a row. A name with no known mark shows none, or `fallback` where the names of a list must stay in line. `ModelMark` is the mark of a model in a list: Anthropic's models carry Claude's.

```tsx
<Branded name={agent.frameworkKey}>
  <Text size="supporting">{agent.framework}</Text>
</Branded>
<OptionRow leading={<BrandMark name="codex" size="md" />} title="Codex" control={radio} selected={false} />
```

Add a mark to the Hades icon registry (`mark(...)`, with its source and licence), then its name to `MARKS` in `src/components/brand-mark.tsx`.

## ProviderLogo

**Import:** `import { ACCOUNT_KIND, PROVIDER_LABEL, ProviderLogo } from '@keelgate/components'`

**When to use:** The mark of the outside system an integration connects, beside the account's name. `PROVIDER_LABEL` is the provider's name and `ACCOUNT_KIND` is its noun for the account.

```tsx
<ProviderLogo provider={integration.provider} size="lg" />
```

---

## IntegrationMark

**Import:** `import { IntegrationMark, useIntegrationSummaries } from '@keelgate/components'`

**When to use:** Beside a connection, MCP server or trigger source an Integration owns. It shows the provider's logo and links to the Integration's page. In a list the link reads "Integration", and its accessible name names the Integration. A detail view passes its own `label`. `useIntegrationSummaries` maps each integration name to its provider, account and connection. Read it once per page and pass the provider down.

```tsx
<IntegrationMark
  integration={row.integration}
  provider={summaries.get(row.integration)?.provider}
/>
```

---

## NewTabLink, AppLink and ExternalLink

**Import:** `import { NewTabLink } from '@keelgate/components/links'`

A raw `<a>` fails `pnpm lint`. Which link to use:

| Where it leads                                                  | Use                                                                                                           |
| --------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| A page of the console, in the same tab                          | `Link` from `next/link` inside a Hades component: `<Button asChild>`, `<NavItem asChild>`. In text, `AppLink` |
| An address that is only known while the page runs, in a new tab | `NewTabLink` inside a `Button asChild` or a `Badge asChild`                                                   |
| A fixed external address                                        | `ExternalLink`, which takes only addresses of the registry in `external-urls.ts`                              |

```tsx
<Button asChild variant="ghost" size="xs">
  <NewTabLink href={APP_ROUTES.agents.run(slug, id)}>Open run</NewTabLink>
</Button>
```

---

## The console's navigation

`src/app/(dashboard)/_utils/nav-entries.ts` holds the whole navigation: groups of places, and the pages of each place. The sidebar shows the places, the top bar the pages of the place a person is on, and Jump to finds all of them. A page adds no tabs of its own for this.

- **A new page** goes into the `pages` of the place it belongs to, with the scope that its layout asks for.
- **Pages that share an address** differ in the `tab` query. The page reads it from `useSearchParams`; the top bar changes it without loading the page again.
- **A new place** makes the sidebar longer. It has to fit a window 750 px high, so it needs a reason to be one click away from everywhere.
