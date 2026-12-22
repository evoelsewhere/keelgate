## Why

Each portal page was built on its own, so the same job looks different from page to page and the content a person came for starts too low. Seen in Storybook on 2026-12-22 (light theme, 1280 x 900 and 375 x 812):

- **The list is below the fold.** On `pages-agents--default` at 1280 the first agent row is under four stat tiles, a spend ring and a running list, more than 900 px down. At 375 the first screen of Agents, Triggers and Model Gateway overview shows a title, controls and tiles, and no row of the list.
- **Blue marks everything.** A selected filter is filled with the same solid blue as the primary button (`SegmentedControl`, `ViewToggle`). Agents shows five solid blue blocks at once, so none of them reads as the next step. `DESIGN.md` allows blue for links, focus and the one interactive accent.
- **One job, several looks.** A single-choice filter is a filled segment (Agents), a tinted pill (Runs, Grants, Skills), or separate outlined boxes (Analytics). Search is on the right in tables, and on the left with a dark outline on Roles, Grants and Skills. Figures come in four designs: `StatTile`, `StatCard`, `GatewayStatTile` and the analytics cards.
- **The main action moves.** "New trigger" and "New Virtual Model" sit inside a table toolbar; "New environment" and "Create role" sit in the page header.
- **Labels shout.** Tile labels, column titles and section labels are 10 to 11 px spaced capitals, the smallest and hardest text on the page.
- **Explanations take permanent space.** Grants, Roles and Budgets keep a boxed paragraph above the list for a reader who has seen it many times.
- **Wizards and states.** On a phone the wizard stepper takes about 135 px on every step. An error inside a table draws a card inside a card and says the same sentence twice (`pages-runs--load-error`).

This change sets the shared parts once. Later changes apply them feature by feature.

It touches none of the three questions' enforcement. It changes how the answers are shown: who an agent is moves into one header, and what a person cannot do still says why.

## What Changes

- `PageHeader` serves list and detail pages: mark, title, status, identity facts, one-sentence description, an optional "About" popover, one primary action and secondary actions.
- New Hades `MetricStrip`: one card with up to six figures divided by hairlines. It replaces walls of tiles. A figure can filter the list below it.
- New Hades `FactList`: label and value pairs for detail rails and dialogs.
- Selection becomes neutral. `SegmentedControl` draws the selected option as an outlined surface, and `ViewToggle` uses it. `FilterChip` is removed; its pages use `SegmentedControl`.
- `DataTable`: search first, then filters, then the columns button and view switch. Column titles in sentence case. Idle sort arrows show on hover, on focus and on touch. A filtered table with no rows offers "Clear filters".
- `RecordList` and `RecordCard`: one card of divided rows on narrow screens, in place of a stack of separate cards.
- `SectionLabel` is sentence case. The capitals stay only as a variant for the account menu, which belongs to the sidebar. `Eyebrow` is removed.
- `Badge`: the neutral variants use the hairline border.
- `EmptyState`: a smaller title, and a `bare` form for use inside a card or table.
- `Wizard`: on narrow screens one line, "Step 2 of 4: Sandbox", replaces the stepper. The rail loses its repeated title.
- `DESIGN.md` gains a "Page patterns" section.

## Capabilities

### New Capabilities

- `portal-page-patterns`: how every portal page presents its header, figures, filters, lists, details, forms, empty, loading, error and read-only states, on wide and narrow screens.

### Modified Capabilities

None.

## Impact

- Code: `frontend/src/packages/hades` (`segmented-control`, `data-table`, `section-label`, `badge`, `empty-state`, `wizard`, `typography`, new `metric-strip` and `fact-list`), `frontend/src/components` (`page-header`, `record-list`, `record-card`, `view-toggle`, `filter-chip`), and the pages that import a removed component.
- No API, data or permission change. No function is removed.
- Approval: `AGENTS.md` asks a human to approve changes to Hades. The user gave that authority to the UI/UX team lead on 2026-12-22; the lead approves the additions and changes listed here.

## Out of scope

- The sidebar and the account menu: structure, items, look and behavior stay the same, checked by comparing pixels.
- The layout of each page. Those changes follow, one per feature, and remove `StatTile`, `StatCard` and `GatewayStatTile` as they go.
- Colors, radii and fonts in the tokens.
