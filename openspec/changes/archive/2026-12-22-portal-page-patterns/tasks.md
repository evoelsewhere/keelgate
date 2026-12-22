## 1. Figures, selection, wizard (ui-dev-a)

- [x] 1.1 Write failing tests: `SegmentedControl` selected option has no `bg-accent` and keeps `aria-pressed`; `hideLabel` gives an accessible name; `MetricStrip` toggles, loads and picks its semantics; wizard step line at a narrow width; `EmptyState` `bare`
- [x] 1.2 `MetricStrip` with story and export
- [x] 1.3 `SegmentedControl` neutral selection, `hideLabel`, `mono`; `ViewToggle` on top of it; delete `FilterChip` and move its five pages
- [x] 1.4 `SectionLabel` sentence case with `variant="overline"`; pass the variant in `sidebar-user-footer.tsx`; delete `Eyebrow`; remove `transform="uppercase"` from pages and shared components, except `record-card.tsx` (task 2.4)
- [x] 1.5 `Badge` neutral borders; `EmptyState` title and `bare`
- [x] 1.6 `Wizard` step line, rail title, step headings; fix the overlapping image row in the environment wizard's sandbox step at 375 px

## 2. Header, tables, records (ui-dev-b)

- [x] 2.1 Write failing tests: `PageHeader` about popover, facts, one `h1`; `DataTable` `aria-sort`, toolbar order, "Clear filters"; `RecordCard` keyboard; `FactList` semantics
- [x] 2.2 `PageHeader` with the new props and stories; `Heading` title size below `md`
- [x] 2.3 `DataTable` toolbar, header row, sort arrows, `aria-sort`, "Clear filters"
- [x] 2.4 `RecordList`, `RecordCardList` and `RecordCard` as divided rows
- [x] 2.5 `FactList` with story and export
- [x] 2.6 Docs: "Page patterns" in `DESIGN.md`; `component-placement.md`, `hades-design-system.md`, `app-components.md`; the capitals rule and small-screen rule in `table-layout.md`

## 3. Checks (ui-lead)

- [x] 3.1 Review on screen: list, detail, wizard, empty and error stories at 375, 768 and 1280 in both themes, with the keyboard
- [x] 3.2 `sidebar-check.cjs` reports no difference
- [x] 3.3 `pnpm lint`, `pnpm type-check`, `pnpm test:unit`, `pnpm test:integration`, `make hades-manifest`, `make hades-check`, `openspec validate portal-page-patterns --strict`
