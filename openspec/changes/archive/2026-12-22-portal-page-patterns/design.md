## Context

The portal is Next.js with Hades (Tailwind, Radix). `DESIGN.md` sets the look: Geist, achromatic, one blue accent. The parts below are shared, so they land before any page is redesigned. Two implementers work at the same time; the tasks split the files so that neither edits the other's.

## Principles for every page

1. **The thing they came for is on the first screen.** At 1280 x 900 the first list row or main content starts within 320 px of the top of the page area. At 375 x 812 it starts within 360 px.
2. **One blue button.** Blue is for the primary action, links, focus, switches that are on, and the first series of a chart.
3. **Say it once.** No title repeated in the body, no box that explains the page, no icon that repeats its label.
4. **Mono is for text a person copies or types:** ids, scopes, commands, hosts. Names, numbers and dates use Geist Sans; numbers use tabular figures.
5. **Sentence case** for every title, button, tab and column.

## Decisions

### PageHeader (Tier 2, `src/components/page-header.tsx`)

```ts
interface PageFact { label: string; value: ReactNode; icon?: IconName; mono?: boolean; copy?: string }
interface PageHeaderProps {
  title: string;
  description?: ReactNode;      // one sentence
  about?: ReactNode;            // popover body; the button is labelled `About ${title}`
  leading?: ReactNode;          // avatar or mark, 40 px
  status?: ReactNode;           // StatusBadge or ManagedInGitBadge, after the title
  facts?: PageFact[];
  primaryAction?: ReactNode;
  actions?: ReactNode;          // secondary actions, before the primary one on wide screens
}
```

- From `lg`: one row. Left: `leading`, then a column with the title row (title, about button, status), the description, the facts. Right: `actions`, `primaryAction`, aligned to the top of the title.
- Below `lg`: the actions form their own row under the text. Below `md`, `primaryAction` comes first and grows; `actions` keep their size. The row wraps only if it must.
- Title: `Heading variant="title"`, which becomes `text-2xl` below `md` and stays `text-3xl` from `md`.
- Facts: one wrapping row, gap 16 px, 13 px muted text. The label is for assistive technology and the native tooltip; the value is visible. A fact with `copy` ends in a `CopyButton`.
- About button: ghost, `icon-sm`, icon `info`, `aria-label="About <title>"`. Popover up to 26rem wide, 14 px text, 16 px padding.
- `actions` alone keeps working as today, so pages move over one at a time.

### MetricStrip (new, Tier 1 molecule, `metric-strip`)

```ts
interface Metric {
  id: string; label: string; value: ReactNode;
  hint?: ReactNode;                                  // one line, 13 px muted
  tone?: 'healthy' | 'degraded' | 'error';           // a status dot before the hint
  onSelect?: () => void; selected?: boolean;         // the figure is a filter
}
interface MetricStripProps { metrics: Metric[]; loading?: boolean; 'aria-label': string }
```

- One surface card with the hairline ring and 12 px radius. Cells are divided by hairlines, with no gap between them. Cell padding 14 px 16 px; 12 px on a phone.
- Label 13 px muted, weight 500. Value 24 px, weight 600, tabular, sans; 20 px below `md`. Hint 13 px subtle, truncated with the full text as its title.
- Columns: 2 below `md`; from `md` the number of metrics, and 3 for six metrics below `lg`. An odd last cell spans both columns on a phone.
- A cell with `onSelect` is a `button` with `aria-pressed`; hover uses `surface-elevated`; selected uses an inset 1 px `--color-border` ring; focus uses the inset double ring.
- Semantics: `<dl>` for a strip without buttons; a `group` with `aria-label` when any cell is a button.
- `loading` keeps labels and draws a skeleton of the value's height.
- No icon, no segment bar, no ring. A breakdown goes in the hint ("38 triggered, 8 manual") or on the page that analyses it.

### SegmentedControl, ViewToggle, FilterChip

- Track: `bg-foreground/[0.04]`, no border, radius 6 px, padding 2 px. Option height 28 px (40 px on touch).
- Selected: `bg-surface`, text `foreground`, weight 500, inset 1 px ring in `--color-border`. Not selected: transparent, text `muted`, weight 500. Weight no longer changes, so `reserveBold` goes.
- Count: same font as the label, `subtle`, tabular.
- New option field `hideLabel?: boolean`: draws only the icon, with the label as `aria-label` and tooltip.
- `ViewToggle` keeps its props and renders a `SegmentedControl` with two `hideLabel` options.
- `FilterChip` is deleted. Runs, Skills, Grants, Vocabulary and MCP servers use `SegmentedControl` in a `ScrollRow`. A resource type keeps its mono label: add `mono?: boolean` to the option.

### DataTable

- Toolbar order: `toolbarTitle`, search, `quickFilters`, then on the right the columns button and `toolbarActions`. Search is `flex: 1 1 14rem`, at most 20rem, and full width on its own row below `md`. `quickFilters` sit in a box that scrolls sideways (`min-w-0 overflow-x-auto`), so nothing is clipped.
- The columns button shows only its icon, `aria-label="Choose columns"`, tooltip "Columns".
- Search, columns button and select have the same 32 px height (40 px on touch).
- Header row: 13 px, weight 500, `muted`, sentence case, no tracking. It stops using `sectionLabelVariants`.
- Set `aria-sort` on the header of the sorted column. The idle sort arrow has opacity 0 until the header is hovered or holds focus, and is always visible under `pointer: coarse`.
- No rows after a search or filter: `filteredEmptyMessage` and a "Clear filters" button. It clears the table's own search and client filters and calls the new optional `onClearFilters`. New optional `filtered?: boolean` tells the table that a filter outside it is active.
- `bodyState` keeps working; pages pass an `EmptyState` with `bare`.

### RecordList and RecordCard

- `RecordList` and `RecordCardList` draw one `Card` with hairline dividers. `RecordCard` draws a flat row, padding 12 px 16 px, with hover and the inset focus ring when it opens something.
- Row: `leading`, title (14 px, 500) and subtitle, `trailing` at the top right, and a 16 px chevron when it opens something.
- `fields` become one wrapping line of "label value" pairs: label `subtle`, value `foreground`, 13 px, gap 12 px. Show at most three; the page picks them.
- `footer` stays for actions.
- The count line moves beside the filters: "13 triggers", 13 px, sans.

### FactList (new, Tier 1 molecule, `fact-list`)

```ts
interface Fact { label: string; value: ReactNode; mono?: boolean; copy?: string }
interface FactListProps { facts: Fact[]; stacked?: boolean }
```

- A `<dl>`. Two columns, label 40% and value 60%, both left-aligned, 14 px, row padding 6 px. `stacked` puts the value under the label for long values. Long values wrap anywhere; `copy` adds a `CopyButton` on the right.
- It replaces `DetailSection`'s `DetailRow` in the model gateway when that page is redesigned.

### SectionLabel and Eyebrow

- `SectionLabel` default: 13 px, weight 500, `muted`, sentence case, no tracking. New `variant="overline"` keeps today's classes. `sidebar-user-footer.tsx` passes `variant="overline"`; nothing else does. This one-word edit is what keeps the account menu unchanged.
- `Eyebrow` is deleted; its users take `SectionLabel`. `transform="uppercase"` goes from pages and shared components.

### Badge

- `secondary`, `outline` and `dim` use `border-border-subtle`. `reserved` keeps the stronger border.

### EmptyState

- Title `Heading variant="label"`; description 14 px muted, at most 45 characters per line (`maxWidth` token nearest 28rem).
- New `bare?: boolean`: no card, for use inside a table or a card.
- An error keeps `role="alert"` where the page sets it today.

### Wizard

- Below `lg`: the step row becomes one line, "Step 2 of 4" in muted text and the step's name in weight 500, over the existing progress bar. The visited steps stay reachable: the line is a button that opens a menu of the visited steps, `aria-label="Steps"`. With one step, no line.
- From `lg`: the rail drops its title, because the header says the same.
- Step headings lose the blue icon tile; `SectionHeading` in a wizard step shows title and description only.

### Charts, for the pages that follow

One question per chart and one y axis. Two measures with different units get two charts. A chart's title is a plain noun phrase with its period. The existing `--block-viz-*` tokens and rules in `DESIGN.md` stay.

### States, widths, themes, keyboard

Each new or changed component has a story with: default, long text, loading where it applies, 375 px, and both themes through the toolbar. Tab order follows the visual order. Focus is visible on every control in both themes.

## Alternatives considered

- **Keep a tile per figure and shrink it.** Six bordered tiles still read as six things. One strip reads as one summary and takes about 90 px.
- **Fill the selected segment with black.** It competes with the primary button. An outline with 3:1 contrast is enough and matches the outline buttons.
- **Give `DataTable` a card mode.** Pages already choose the record's three facts for narrow screens through `RecordList`, which a generic mode cannot do.

## Risks

- Tests that look for capitals, tooltip text or chip roles will fail. Fix the test when the spec changed the behavior, and only then.
- Pages look uneven until each is redesigned. The order of the feature changes keeps this short.
- The sidebar shares `Button`, `NavItem`, `Popover`, `Text` and `Separator`. This change edits none of them. `sidebar-check.cjs` compares 24 images before the commit.
