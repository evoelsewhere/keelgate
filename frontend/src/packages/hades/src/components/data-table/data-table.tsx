'use client';

/**
 * @tier 1 — Zero keelgate domain knowledge. Could be extracted to a standalone library.
 *
 * Hades – DataTable
 *
 * The opinionated high-level table component. CSS grid layout (no `<table>`
 * elements), matching the visual language of the former DataGrid primitive.
 * Encapsulates search, sort, client/server-side filtering, column visibility,
 * and optional client-side pagination — all driven from a column-definition
 * array and a dataset. Built on @tanstack/react-table internally; consumers
 * never import TanStack directly.
 *
 * ## DataTable vs SmartTable decision tree
 *
 * ```
 * Are you building inside (dashboard)/ (authenticated shell)?
 * ├── No  → use DataTable from @keelgate/hades
 * └── Yes → Does this table need column visibility persisted per user?
 *           ├── No  → use DataTable from @keelgate/hades
 *           └── Yes → use SmartTable from @keelgate/components  ← default choice
 * ```
 *
 * `SmartTable` is the default for the dashboard. Reach for `DataTable` directly
 * only when the component renders outside `(dashboard)/layout.tsx` (no
 * PreferencesProvider), column visibility is managed externally, or the table
 * has no toggleable columns.
 *
 * ## Per-row derived values pattern
 *
 * When multiple cells in a row depend on the same derived computation, define a
 * view-model type that carries the pre-computed fields, transform the raw data
 * in a `useMemo`, and use the enriched type as `TData`.
 *
 * ```tsx
 * interface DisplayRow extends RawRow {
 *   failures: number
 *   activity: number[]
 * }
 * const rows = useMemo<DisplayRow[]>(() => (
 *   raw.map(r => ({ ...r, failures: computeFailures(r), activity: computeActivity(r) }))
 * ), [raw])
 * <DataTable data={rows} columns={columns} getRowKey={(r) => r.id} />
 * ```
 *
 * ## Pagination patterns
 *
 * **Client-side** — pass the `pagination` prop; DataTable owns all page state:
 * ```tsx
 * <DataTable data={allRows} columns={columns} getRowKey={(r) => r.id}
 *   pagination={{ pageSizeOptions: [10, 25, 50], defaultPageSize: 25 }}
 *   noun="triggers" />
 * ```
 *
 * **Server-side** — manage page state externally, pass the current page slice
 * as `data`. Render your own pagination controls beneath the table.
 *
 * **Loaded on demand:** pass `hasMore`, `onLoadMore` and `loadingMore` with
 * `pagination` when `data` is the rows fetched so far. The footer reads
 * "1–25 of 50+", and the next-page button on the last loaded page asks for more
 * rows and turns the page once they arrive.
 *
 * **Server-side sort** — provide `onSortChange`; DataTable delegates reordering
 * to the consumer and disables client-side sort.
 */

import * as React from 'react';
import {
  useReactTable,
  getCoreRowModel,
  getSortedRowModel,
  type ColumnDef,
  type SortingState,
  type VisibilityState,
} from '@tanstack/react-table';
import { cn } from '../../utils';
import { TOUCH_MARGIN, TOUCH_MARGIN_Y } from '../../touch-target';
import { Popover, PopoverContent, PopoverTrigger } from '../popover';
import { Button } from '../button';
import { Icon } from '../icon';
import { NativeSelect } from '../native-select';
import { Tooltip, TooltipTrigger, TooltipContent } from '../tooltip';

// ─── Filter types ──────────────────────────────────────────────────────────────

/**
 * A single option displayed inside a column filter popover.
 */
export interface DataTableFilterOption {
  value: string;
  label: string;
  /**
   * Optional color-dot rendered before the label.
   * Pass a Tailwind background-color class, e.g. `'bg-status-healthy'`.
   */
  dot?: string;
  /** Other words the filter's search finds the option by, such as the code behind a readable label. */
  keywords?: string;
}

/**
 * Client-side column filter. Hades owns the `selected` Set. Rows are
 * pre-filtered in-component. No external state management required.
 */
export interface DataTableClientFilter<TData> {
  mode: 'client';
  options: DataTableFilterOption[];
  /**
   * Render a search box and a scrollable list in the filter popover. Use for
   * filters with many options (e.g. scopes). Selection is multi-select; how
   * multiple selections combine is up to `filterFn` (union = `some`).
   */
  searchable?: boolean;
  /** Render option labels in a monospaced face (scope strings, IDs). */
  mono?: boolean;
  /**
   * Return true if the row should be included given the active selections.
   * Only called when `selected.size > 0`.
   */
  filterFn: (row: TData, selected: Set<string>) => boolean;
}

/**
 * Server-side column filter. The consumer owns the selected state and
 * triggers a new data fetch when selection changes.
 */
export interface DataTableServerFilter {
  mode: 'server';
  options: DataTableFilterOption[];
  /** See `DataTableClientFilter.searchable`. */
  searchable?: boolean;
  /** See `DataTableClientFilter.mono`. */
  mono?: boolean;
  /** Currently selected values — managed externally by the consumer. */
  selected: Set<string>;
  onToggle: (value: string) => void;
  /** Called when the user clears the filter. Omit to hide the clear button. */
  onClear?: () => void;
}

/** Union of client-managed and server-managed filter modes. */
export type DataTableColumnFilter<TData> = DataTableClientFilter<TData> | DataTableServerFilter;

// ─── Column definition ─────────────────────────────────────────────────────────

export interface DataTableColumn<TData> {
  /** Unique stable identifier. Used as a React key and in visibility state. */
  id: string;
  /** Column header label. */
  header: string;
  /** Optional tooltip shown on an info icon next to the header label. */
  headerTooltip?: string;
  /**
   * CSS grid column sizing value for this column.
   * Examples: '1fr', '168px', 'minmax(0, 1.1fr)', '74px'
   * Values are assembled into the grid-template-columns string in column order.
   * Defaults to '1fr' when omitted.
   */
  gridWidth?: string;
  /**
   * Minimum width of this column's grid track, as a CSS length (e.g. '8rem').
   * Flexible columns (`fr` or `minmax(0, …fr)`) never shrink below it, so
   * content is clipped with an ellipsis instead of collapsing the column.
   * Defaults to `DEFAULT_COLUMN_MIN_WIDTH` for flexible columns. Fixed-length
   * `gridWidth` values are left as-is unless `minWidth` is set explicitly.
   */
  minWidth?: string;
  /**
   * Let this column's cell content wrap onto multiple lines instead of being
   * clipped with an ellipsis. Defaults to false.
   */
  wrap?: boolean;
  /** Renders the cell content for a given data row. */
  cell: (row: TData) => React.ReactNode;
  /** Whether a sort button is rendered on this column. Defaults to false. */
  sortable?: boolean;
  /**
   * Extract the primitive value used for sort comparisons.
   * Required when `sortable` is true.
   */
  sortAccessor?: (row: TData) => string | number;
  /** Initial column visibility. Defaults to true. */
  defaultVisible?: boolean;
  /**
   * Locked columns are always visible and excluded from the column visibility
   * toggle. The first locked column is pinned sticky-left when the table
   * scrolls horizontally.
   */
  locked?: boolean;
  /**
   * Pins this column to the right edge when the table scrolls horizontally, so
   * the other columns scroll underneath it and it is never pushed off screen.
   * Use it for the row-actions column. Only the first column with `pinEnd` is
   * pinned.
   */
  pinEnd?: boolean;
  /** Header and cell text alignment. Defaults to 'left'. */
  align?: 'left' | 'right' | 'center';
  /** Column-level filter. Omit for non-filterable columns. */
  filter?: DataTableColumnFilter<TData>;
}

// ─── Table props ───────────────────────────────────────────────────────────────

export interface DataTableProps<TData> {
  data: TData[];
  columns: DataTableColumn<TData>[];
  getRowKey: (row: TData) => string;

  // Row interaction
  onRowClick?: (row: TData) => void;
  /**
   * Per-row accessible label announced by screen readers when a clickable row
   * receives focus. Required when `onRowClick` is provided.
   * Example: `rowLabel={(row) => \`Open ${row.name}\`}`
   */
  rowLabel?: (row: TData) => string;

  /**
   * Rows that open in place. Controlled: pass the keys (from `getRowKey`) of the
   * rows that are open, and `onExpandedChange` is called when a row is clicked or
   * activated from the keyboard. A caller that wants one open row at a time closes
   * the others itself; one that wants several leaves them. When `renderExpanded` is
   * given, activating a row toggles it instead of calling `onRowClick`.
   */
  expandedKeys?: ReadonlySet<string>;
  onExpandedChange?: (key: string, expanded: boolean) => void;
  /** The content under an open row, spanning every column. */
  renderExpanded?: (row: TData) => React.ReactNode;

  // Search
  searchPlaceholder?: string;
  /** Filters the rows by the search text. Leave it out when the server does the search. */
  searchFn?: (row: TData, query: string) => boolean;
  /**
   * Controlled search text. Provide it, with `onSearchChange`, to own the query outside the
   * table, for example to share one search box between a table and a card view. Leave it out
   * and the table keeps the query itself. Like a native input, pick one mode for the table's
   * lifetime: without `onSearchChange` a controlled box cannot be edited, and going from a
   * string to `undefined` falls back to the table's own stale text.
   */
  searchQuery?: string;
  /**
   * Called with the new text whenever the search box changes. Given without `searchFn`, the
   * table shows the box and leaves every row in, for a page that searches on the server.
   */
  onSearchChange?: (query: string) => void;

  // Sort
  defaultSortId?: string;
  defaultSortDir?: 'asc' | 'desc';
  /**
   * When provided, disables client-side row reordering. The consumer is
   * responsible for refetching with the new sort params.
   */
  onSortChange?: (columnId: string, dir: 'asc' | 'desc') => void;

  // Column visibility (hook-in for external persistence; used by SmartTable)
  initialColumnVisibility?: Record<string, boolean>;
  onColumnVisibilityChange?: (id: string, visible: boolean) => void;

  // Toolbar, in this order: title, search, quick filters, then on the right the columns button
  // and the actions. It is left out when there is nothing to put in it.
  /** Controls on the right, after the columns button. */
  toolbarActions?: React.ReactNode;
  /** First in the toolbar — use for a section title. */
  toolbarTitle?: React.ReactNode;
  /** After the search box, in a row of its own that scrolls sideways when it does not fit. */
  quickFilters?: React.ReactNode;
  /**
   * A filter held outside the table is narrowing the rows. With no rows to show, the table then
   * says that nothing matches rather than that there is nothing.
   */
  filtered?: boolean;
  /**
   * Clears the filters the page holds. "Clear filters", offered when a search or a filter leaves
   * no rows, calls it after clearing the table's own search and column filters.
   */
  onClearFilters?: () => void;
  /**
   * Names the filters the page holds. A new value turns the table back to its first page and keeps
   * the search and the focus, which a new `key` would lose.
   */
  resetKey?: string;

  // Empty / error states
  emptyMessage?: string;
  filteredEmptyMessage?: string;
  error?: React.ReactNode;
  /**
   * Shown in the body in place of the rows, such as a loading, empty or error state of the
   * page's own. The toolbar and the column headers stay, so their filters can still change.
   */
  bodyState?: React.ReactNode;

  /**
   * Whether the toolbar offers the Columns menu. Defaults to true. Turn it off for a table
   * with few columns, or one in a space too narrow to spare the button.
   */
  columnToggle?: boolean;

  /**
   * Leaves out the column header row, for a list whose rows explain themselves. Sorting by
   * `defaultSortId` still applies; there is no header to change it from.
   */
  hideHeader?: boolean;
  /**
   * Draws no box around the table, for a section that stands on the page's own sheet. The rows keep
   * their padding and reach out by as much, so their text lines up with the headings around them.
   */
  plain?: boolean;

  /**
   * A CSS height past which the rows scroll inside the table, with the header kept in view,
   * e.g. `'24rem'`. Without it the table is as tall as its rows and the page scrolls.
   */
  maxHeight?: string;

  // Pagination noun (shown in footer)
  noun?: string;

  /**
   * When provided, enables client-side pagination via an internal footer.
   * For server-side pagination, manage page state externally and pass the
   * current page's slice as `data`.
   */
  pagination?: {
    pageSizeOptions: readonly number[];
    defaultPageSize?: number;
    /** More rows exist than `data` holds. The total reads "N+" until they are loaded. */
    hasMore?: boolean;
    /** Asks for more rows when the next page runs past `data`. */
    onLoadMore?: () => void;
    /** More rows are on their way. Next is disabled until they land or the request fails. */
    loadingMore?: boolean;
  };
}

// ─── Internal context ──────────────────────────────────────────────────────────

/** Floor for flexible columns that do not declare their own `minWidth`. */
const DEFAULT_COLUMN_MIN_WIDTH = '5rem';

/**
 * Splits `minmax(min, max)` at its first comma. A string parse rather than a
 * regular expression: the pattern needed overlapping whitespace groups, which
 * backtrack badly on a long run of spaces.
 */
function parseMinmax(track: string): { min: string; max: string } | null {
  const trimmed = track.trim();
  if (!trimmed.startsWith('minmax(') || !trimmed.endsWith(')')) return null;
  const inner = trimmed.slice('minmax('.length, -1);
  const comma = inner.indexOf(',');
  if (comma < 0) return null;
  const min = inner.slice(0, comma).trim();
  const max = inner.slice(comma + 1).trim();
  return min && max ? { min, max } : null;
}

/**
 * Resolves a column to its `grid-template-columns` track. A bare `1fr` track
 * has an automatic minimum of zero here (cells are `min-w-0`), so without a
 * floor a flexible column collapses to a few pixels when its neighbours are
 * wide.
 */
function gridTrack<TData>(col: DataTableColumn<TData>): string {
  const width = col.gridWidth ?? '1fr';
  const minmax = parseMinmax(width);
  if (minmax) {
    const { min, max } = minmax;
    const floor = col.minWidth ?? (parseFloat(min) === 0 ? DEFAULT_COLUMN_MIN_WIDTH : min);
    return `minmax(${floor}, ${max})`;
  }
  if (width.endsWith('fr')) return `minmax(${col.minWidth ?? DEFAULT_COLUMN_MIN_WIDTH}, ${width})`;
  return col.minWidth ? `minmax(${col.minWidth}, ${width})` : width;
}

// Clip overflowing content to the cell. Ellipsis only applies to text that is
// a direct inline child of the clipping box, so the same treatment is applied
// to the cell's children and grandchildren (a value in a Stack, a chip in a
// wrapping list).
const CELL_CLIP =
  'overflow-hidden text-ellipsis whitespace-nowrap ' +
  '[&>*]:max-w-full [&>*]:overflow-hidden [&>*]:text-ellipsis ' +
  '[&>*>*]:max-w-full [&>*>*]:overflow-hidden [&>*>*]:text-ellipsis';

/**
 * Cell wrapper: clips overflow (or wraps, when `wrap`) and, on hover, sets a
 * native `title` with the full text when something is actually truncated.
 */
function DataTableCell({
  wrap,
  className,
  children,
}: {
  wrap?: boolean | undefined;
  className?: string;
  children: React.ReactNode;
}) {
  const ref = React.useRef<HTMLDivElement>(null);

  const handleMouseEnter = () => {
    const el = ref.current;
    if (!el || wrap) return;
    const truncated = [el, ...Array.from(el.querySelectorAll<HTMLElement>('*'))].some(
      (n) => n.scrollWidth > n.clientWidth + 1,
    );
    const text = el.textContent?.trim();
    if (truncated && text) el.title = text;
    else el.removeAttribute('title');
  };

  return (
    <div
      ref={ref}
      role="cell"
      onMouseEnter={handleMouseEnter}
      className={cn('min-w-0', wrap ? 'whitespace-normal' : CELL_CLIP, className)}
    >
      {children}
    </div>
  );
}

// A pinned cell must be solid across the whole row, or scrolled columns show
// through around its content. Rows centre their cells, so a pinned cell would
// otherwise be only as tall as its content. These classes stretch it to the row's
// full height, cancel the row's vertical padding with negative margins and
// matching padding, and re-centre the content. Horizontal padding is handled
// per side (`-ml-4 pl-4` / `-mr-4 pr-4`) at the use site.
const PINNED_FILL_BODY = 'z-10 -my-3 flex items-center self-stretch py-3 transition-colors';
const PINNED_FILL_HEADER = 'z-10 -my-[9px] flex items-center self-stretch py-[9px]';

/**
 * The edge and background of a pinned cell. It always reserves a transparent
 * 1px border, so nothing shifts when it appears, and it only gets a line and
 * elevation while scrolled content is actually sitting underneath it
 * (`overlapping`).
 *
 * Elevation reads differently per theme. Dark is the default theme, where a
 * shadow on a near-black surface is barely visible, so it also takes the
 * `surface-elevated` tone and a stronger shadow. Light overrides both with the
 * plain surface and a much softer shadow. The line is the same subtle colour as
 * the row dividers in both.
 */
function pinnedEdge(side: 'start' | 'end', overlapping: boolean): string {
  const border = side === 'start' ? 'border-r' : 'border-l';
  if (!overlapping) return cn(border, 'border-transparent bg-surface');
  return side === 'start'
    ? `${border} border-border-subtle bg-surface-elevated shadow-[8px_0_12px_-6px_rgb(0_0_0/0.8)] [[data-theme=light]_&]:bg-surface [[data-theme=light]_&]:shadow-[6px_0_8px_-6px_rgb(0_0_0/0.15)]`
    : `${border} border-border-subtle bg-surface-elevated shadow-[-8px_0_12px_-6px_rgb(0_0_0/0.8)] [[data-theme=light]_&]:bg-surface [[data-theme=light]_&]:shadow-[-6px_0_8px_-6px_rgb(0_0_0/0.15)]`;
}

const COLUMN_GAP_PX = 14;
const ROW_PADDING_PX = 32; // 16px on each side of a row

/**
 * The narrowest a column's track can get, as a CSS length. Anything that is
 * not a `px` or `rem` length (for example `auto`) counts as zero.
 */
function minTrackLength<TData>(col: DataTableColumn<TData>): string {
  const track = gridTrack(col);
  const minmax = parseMinmax(track);
  const min = (minmax ? minmax.min : track).trim();
  return /^[\d.]+(rem|px)$/.test(min) ? min : '0px';
}

/**
 * The width below which the columns cannot shrink any further: every column at
 * its minimum, plus the gaps and the row padding. The table body scrolls
 * horizontally only once its container is narrower than this, so scrolling is
 * a last resort after every column has hit its minimum.
 */
export function tableMinWidth<TData>(columns: readonly DataTableColumn<TData>[]): string {
  const fixed = COLUMN_GAP_PX * Math.max(columns.length - 1, 0) + ROW_PADDING_PX;
  return `calc(${[...columns.map(minTrackLength), `${fixed}px`].join(' + ')})`;
}

interface DataTableContext {
  gridTemplateColumns: string;
}

const DataTableCtx = React.createContext<DataTableContext>({
  gridTemplateColumns: '1fr',
});

// ─── Component ─────────────────────────────────────────────────────────────────

export function DataTable<TData>({
  data,
  columns: columnDefs,
  getRowKey,
  onRowClick,
  rowLabel,
  expandedKeys,
  onExpandedChange,
  renderExpanded,
  searchPlaceholder,
  searchFn,
  searchQuery: controlledSearchQuery,
  onSearchChange,
  defaultSortId,
  defaultSortDir = 'asc',
  onSortChange,
  initialColumnVisibility,
  onColumnVisibilityChange,
  toolbarActions,
  toolbarTitle,
  quickFilters,
  filtered = false,
  onClearFilters,
  resetKey = '',
  emptyMessage = 'No records found.',
  filteredEmptyMessage = 'No records match your filters.',
  error,
  bodyState,
  noun = 'records',
  columnToggle = true,
  hideHeader = false,
  plain = false,
  maxHeight,
  pagination,
}: DataTableProps<TData>) {
  // ── State ───────────────────────────────────────────────────────────────────
  const tableId = React.useId();

  const [uncontrolledSearchQuery, setUncontrolledSearchQuery] = React.useState('');
  const searchQuery = controlledSearchQuery ?? uncontrolledSearchQuery;
  const setSearchQuery = (query: string) => {
    if (controlledSearchQuery === undefined) setUncontrolledSearchQuery(query);
    onSearchChange?.(query);
  };

  const searchRef = React.useRef<HTMLInputElement>(null);
  const hasSearch = searchFn !== undefined || onSearchChange !== undefined;
  const [clientFilters, setClientFilters] = React.useState<Record<string, Set<string>>>({});

  const [sorting, setSorting] = React.useState<SortingState>(() =>
    defaultSortId ? [{ id: defaultSortId, desc: defaultSortDir === 'desc' }] : [],
  );

  const [columnVisibility, setColumnVisibility] = React.useState<VisibilityState>(() => {
    const vis: VisibilityState = {};
    columnDefs.forEach((col) => {
      if (!col.locked) {
        const initial = initialColumnVisibility?.[col.id];
        if (initial !== undefined) {
          vis[col.id] = initial;
        } else {
          vis[col.id] = col.defaultVisible ?? true;
        }
      }
    });
    return vis;
  });

  // Client-side pagination state (only when pagination prop is provided)
  const [page, setPage] = React.useState(0);
  const [pageSize, setPageSize] = React.useState(
    pagination?.defaultPageSize ?? pagination?.pageSizeOptions[0] ?? 25,
  );

  // ── Pre-filter (search + client-side column filters) ────────────────────────

  const filteredData = React.useMemo(() => {
    let result = data;

    if (searchFn && searchQuery.trim()) {
      const q = searchQuery.trim().toLowerCase();
      result = result.filter((row) => searchFn(row, q));
    }

    for (const col of columnDefs) {
      if (col.filter?.mode === 'client') {
        const selected = clientFilters[col.id];
        if (selected && selected.size > 0) {
          const { filterFn } = col.filter as DataTableClientFilter<TData>;
          result = result.filter((row) => filterFn(row, selected));
        }
      }
    }

    return result;
  }, [data, searchQuery, searchFn, clientFilters, columnDefs]);

  // ── TanStack column definitions ─────────────────────────────────────────────

  const tanstackColumns = React.useMemo<ColumnDef<TData, unknown>[]>(
    () =>
      columnDefs.map((col) => ({
        id: col.id,
        accessorFn:
          col.sortable && col.sortAccessor
            ? (row: TData) => (col.sortAccessor as (r: TData) => string | number)(row)
            : () => null,
        header: col.header,
        cell: ({ row }) => col.cell(row.original),
        enableSorting: col.sortable ?? false,
        enableHiding: !(col.locked ?? false),
        sortingFn: 'alphanumeric' as const,
      })),
    [columnDefs],
  );

  // ── Stable row model factories ──────────────────────────────────────────────

  const coreRowModelRef = React.useRef<ReturnType<typeof getCoreRowModel> | null>(null);
  if (!coreRowModelRef.current) coreRowModelRef.current = getCoreRowModel();
  const sortedRowModelRef = React.useRef<ReturnType<typeof getSortedRowModel> | null>(null);
  if (!sortedRowModelRef.current) sortedRowModelRef.current = getSortedRowModel();

  // ── TanStack table instance ─────────────────────────────────────────────────
  // eslint-disable-next-line react-hooks/incompatible-library
  const table = useReactTable({
    data: filteredData,
    columns: tanstackColumns,
    state: { sorting, columnVisibility },
    onSortingChange: setSorting,
    onColumnVisibilityChange: setColumnVisibility,
    getCoreRowModel: coreRowModelRef.current,
    getSortedRowModel: sortedRowModelRef.current,
    manualFiltering: true,
    manualSorting: onSortChange !== undefined,
    enableSortingRemoval: false,
  });

  // ── Sort cycling: asc ↔ desc ───────────────────────────────────────────────

  const handleSort = React.useCallback(
    (columnId: string) => {
      const existing = sorting.find((s) => s.id === columnId);
      const entry = { id: columnId, desc: existing ? !existing.desc : false };
      const next: SortingState = [entry];
      setSorting(next);
      onSortChange?.(entry.id, entry.desc ? 'desc' : 'asc');
    },
    [sorting, setSorting, onSortChange],
  );

  // ── Client filter handlers ──────────────────────────────────────────────────

  function toggleClientFilter(columnId: string, value: string) {
    setClientFilters((prev) => {
      const current = prev[columnId] ?? new Set<string>();
      const next = new Set(current);
      if (next.has(value)) next.delete(value);
      else next.add(value);
      return { ...prev, [columnId]: next };
    });
  }

  function clearClientFilter(columnId: string) {
    setClientFilters((prev) => {
      const next = { ...prev };
      delete next[columnId];
      return next;
    });
  }

  // ── Pagination handlers ─────────────────────────────────────────────────────

  function handlePageChange(nextPage: number) {
    setPage(nextPage);
  }

  function handlePageSizeChange(nextSize: number) {
    setPageSize(nextSize);
    setPage(0);
  }

  // Reset page to 0 when the search query, a client-side column filter or the caller's filter changes.
  // Serialise Set values by sorting their entries so the key changes reliably
  // when selections toggle (JSON.stringify renders Sets as `{}` always).
  const filterKey = React.useMemo(() => {
    const setEntries = Object.entries(clientFilters)
      .map(([colId, sel]) => `${colId}:${[...sel].sort().join(',')}`)
      .join('|');
    return `${searchQuery}||${setEntries}||${resetKey}`;
  }, [searchQuery, clientFilters, resetKey]);

  const prevFilterKeyRef = React.useRef(filterKey);
  React.useEffect(() => {
    if (filterKey !== prevFilterKeyRef.current) {
      prevFilterKeyRef.current = filterKey;
      setPage(0);
    }
  }, [filterKey]);

  // ── Derived row data ────────────────────────────────────────────────────────

  const allRows = table.getRowModel().rows;

  // Clamp page to valid range when data shrinks (e.g. a prop-driven filter
  // upstream reduces the row count, making the current page out of range).
  // Use a layout effect so we never call setState during render.
  const safePageCount = pagination ? Math.max(1, Math.ceil(allRows.length / pageSize)) : 1;
  const safePage = Math.min(page, safePageCount - 1);
  React.useLayoutEffect(() => {
    if (safePage !== page) setPage(safePage);
  }, [safePage, page]);

  const nextPage = useNextPage(pagination, allRows.length, safePage, pageSize, setPage, filterKey);

  const paginatedRows = React.useMemo(() => {
    if (!pagination) return allRows;
    const start = safePage * pageSize;
    return allRows.slice(start, start + pageSize);
  }, [allRows, pagination, safePage, pageSize]);

  const visibleColDefs = columnDefs.filter((col) => {
    if (col.locked) return true;
    return columnVisibility[col.id] !== false;
  });

  // ── Grid context value ──────────────────────────────────────────────────────

  const gridTemplateColumns = visibleColDefs.map(gridTrack).join(' ');

  // ── Derived display state ───────────────────────────────────────────────────

  const searching = searchQuery.trim().length > 0;
  const columnFiltered = Object.values(clientFilters).some((set) => set.size > 0);
  const activeServerFilters = columnDefs.flatMap((col) =>
    col.filter?.mode === 'server' && col.filter.selected.size > 0 ? [col.filter] : [],
  );
  const hasActiveFilters =
    filtered || searching || columnFiltered || activeServerFilters.length > 0;
  // Offered only where it would do something.
  const canClearFilters =
    hasActiveFilters &&
    (searching ||
      columnFiltered ||
      onClearFilters !== undefined ||
      activeServerFilters.some((filter) => filter.onClear !== undefined));

  function clearFilters() {
    if (searchQuery !== '') setSearchQuery('');
    setClientFilters({});
    activeServerFilters.forEach((filter) => filter.onClear?.());
    onClearFilters?.();
    // The button goes away with the empty rows; keep the keyboard in the table.
    searchRef.current?.focus();
  }

  const pinnedColId = columnDefs.find((c) => c.locked)?.id;
  const pinnedEndColId = visibleColDefs.find((c) => c.pinEnd)?.id;

  // Whether scrolled columns are currently sitting under a pinned column: the
  // left one once scrolled away from the start, the right one while there is
  // more to the right. Only then do pinned cells get an edge and shadow.
  const scrollRef = React.useRef<HTMLDivElement>(null);
  const [overlap, setOverlap] = React.useState({ start: false, end: false });
  React.useLayoutEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const update = () => {
      const start = el.scrollLeft > 1;
      const end = el.scrollLeft + el.clientWidth < el.scrollWidth - 1;
      setOverlap((prev) => (prev.start === start && prev.end === end ? prev : { start, end }));
    };
    el.addEventListener('scroll', update, { passive: true });
    // The observer's first callback computes the initial state, and it fires
    // again whenever the viewport or the set of columns changes the content width.
    let observer: ResizeObserver | undefined;
    if (typeof ResizeObserver !== 'undefined') {
      observer = new ResizeObserver(update);
      observer.observe(el);
      if (el.firstElementChild) observer.observe(el.firstElementChild);
    }
    return () => {
      el.removeEventListener('scroll', update);
      observer?.disconnect();
    };
  }, []);

  const toolbarColumnItems = columnDefs
    .filter((c) => !c.locked)
    .map((c) => ({
      id: c.id,
      label: c.header,
      visible: columnVisibility[c.id] !== false,
    }));

  // Pagination window
  const from = pagination && allRows.length > 0 ? safePage * pageSize + 1 : 1;
  const to = pagination ? Math.min((safePage + 1) * pageSize, allRows.length) : allRows.length;

  // ── Render ──────────────────────────────────────────────────────────────────

  return (
    <DataTableCtx.Provider value={{ gridTemplateColumns }}>
      <div
        className={cn(
          'overflow-hidden',
          plain ? '-mx-4' : 'rounded-lg border border-border-subtle bg-surface',
        )}
      >
        {/* Toolbar */}
        <DataTableToolbar
          plain={plain}
          searchQuery={searchQuery}
          onSearchChange={setSearchQuery}
          searchPlaceholder={searchPlaceholder}
          searchRef={searchRef}
          hasSearch={hasSearch}
          columnItems={columnToggle ? toolbarColumnItems : []}
          onColumnToggle={(id) => {
            const col = table.getColumn(id);
            if (!col) return;
            const newVisible = !col.getIsVisible();
            col.toggleVisibility();
            onColumnVisibilityChange?.(id, newVisible);
          }}
          actions={toolbarActions}
          quickFilters={quickFilters}
          title={toolbarTitle}
        />

        {/* The header and body scroll together, horizontally, and only once the
            container is narrower than every column at its minimum width. The
            toolbar and pagination stay put. */}
        {/* A styled WebKit scrollbar is always drawn, unlike the default overlay
            scrollbar that macOS hides until you scroll. That is what tells the
            user the table scrolls. */}
        <div
          ref={scrollRef}
          style={maxHeight !== undefined ? { maxHeight, overflowY: 'auto' } : undefined}
          className="overflow-x-auto [&::-webkit-scrollbar]:h-2.5 [&::-webkit-scrollbar-thumb]:rounded-full [&::-webkit-scrollbar-thumb]:bg-border [&::-webkit-scrollbar-thumb:hover]:bg-subtle [&::-webkit-scrollbar-track]:bg-surface-elevated"
        >
          <div style={{ minWidth: tableMinWidth(visibleColDefs) }}>
            {/* Only the header and rows belong to the table role; the toolbar and pagination are outside it. */}
            <div role="table" aria-label={noun}>
              {!hideHeader && (
                <DataTableHeader
                  columnDefs={visibleColDefs}
                  allColumnDefs={columnDefs}
                  sorting={sorting}
                  clientFilters={clientFilters}
                  onSort={handleSort}
                  onToggleClientFilter={toggleClientFilter}
                  onClearClientFilter={clearClientFilter}
                  pinnedColId={pinnedColId}
                  pinnedEndColId={pinnedEndColId}
                  overlap={overlap}
                />
              )}

              {/* Body */}
              <div role="rowgroup">
                {error || bodyState ? (
                  <div role="row">
                    <div role="cell" className="px-4 py-8">
                      {error || bodyState}
                    </div>
                  </div>
                ) : paginatedRows.length === 0 ? (
                  <div role="row">
                    <div
                      role="cell"
                      className="flex flex-col items-center gap-2 px-5 py-10 text-center"
                    >
                      <p className="text-sm text-subtle">
                        {hasActiveFilters ? filteredEmptyMessage : emptyMessage}
                      </p>
                      {canClearFilters && (
                        <Button variant="outline" size="sm" onClick={clearFilters}>
                          Clear filters
                        </Button>
                      )}
                    </div>
                  </div>
                ) : (
                  paginatedRows.map((row, rowIndex) => {
                    const label = rowLabel ? rowLabel(row.original) : undefined;
                    const rowKey = getRowKey(row.original);
                    const expandable = renderExpanded !== undefined;
                    const expanded = expandable && expandedKeys?.has(rowKey) === true;
                    const clickable = expandable || !!onRowClick;
                    const activate = () => {
                      if (expandable) onExpandedChange?.(rowKey, !expanded);
                      else onRowClick?.(row.original);
                    };
                    return (
                      <React.Fragment key={rowKey}>
                        <div
                          role="row"
                          aria-label={label}
                          aria-expanded={expandable ? expanded : undefined}
                          aria-controls={expanded ? `${tableId}-expanded-${rowIndex}` : undefined}
                          tabIndex={clickable ? 0 : undefined}
                          onClick={clickable ? activate : undefined}
                          onKeyDown={
                            clickable
                              ? (e) => {
                                  if (
                                    (e.key === 'Enter' || e.key === ' ') &&
                                    e.target === e.currentTarget
                                  ) {
                                    e.preventDefault();
                                    activate();
                                  }
                                }
                              : undefined
                          }
                          className={cn(
                            'group grid items-center px-4 py-3',
                            // The last row has no line under it (same CSS trick as DataGrid).
                            // Without a box the rows are parted by space alone.
                            !plain &&
                              'border-b border-border-subtle [&:not(:has(~[role=row]))]:border-b-0',
                            clickable &&
                              'cursor-pointer transition-colors hover:bg-[color-mix(in_srgb,var(--color-foreground)_4%,var(--color-surface))] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent',
                          )}
                          style={{ gridTemplateColumns, columnGap: '14px' }}
                        >
                          {visibleColDefs.map((colDef) => {
                            const isPinned = colDef.id === pinnedColId;
                            const isPinnedEnd = colDef.id === pinnedEndColId;
                            return (
                              <DataTableCell
                                key={colDef.id}
                                wrap={colDef.wrap}
                                className={cn(
                                  colDef.align === 'right' && 'text-right',
                                  colDef.align === 'center' && 'text-center',
                                  isPinned &&
                                    `${PINNED_FILL_BODY} -ml-4 pl-4 sticky left-0 ${pinnedEdge('start', overlap.start)}`,
                                  isPinned &&
                                    clickable &&
                                    'group-hover:bg-[color-mix(in_srgb,var(--color-foreground)_4%,var(--color-surface))]',
                                  isPinnedEnd &&
                                    `${PINNED_FILL_BODY} -mr-4 justify-center pl-2 pr-2 sticky right-0 ${pinnedEdge('end', overlap.end)}`,
                                  isPinnedEnd &&
                                    clickable &&
                                    'group-hover:bg-[color-mix(in_srgb,var(--color-foreground)_4%,var(--color-surface))]',
                                )}
                              >
                                {colDef.cell(row.original)}
                              </DataTableCell>
                            );
                          })}
                        </div>
                        {expanded && (
                          <div
                            role="row"
                            id={`${tableId}-expanded-${rowIndex}`}
                            className="border-b border-border-subtle bg-surface-elevated px-4 py-3 [&:not(:has(~[role=row]))]:border-b-0"
                          >
                            <div role="cell">{renderExpanded(row.original)}</div>
                          </div>
                        )}
                      </React.Fragment>
                    );
                  })
                )}
              </div>
            </div>
          </div>
        </div>

        {/* Pagination footer */}
        {pagination && nextPage.footer && (
          <DataTablePagination
            from={from}
            to={to}
            total={allRows.length}
            more={nextPage.more}
            page={safePage}
            pageSize={pageSize}
            pageSizeOptions={pagination.pageSizeOptions}
            onPageChange={handlePageChange}
            onNextPage={nextPage.go}
            nextDisabled={nextPage.disabled}
            onPageSizeChange={handlePageSizeChange}
            noun={noun}
          />
        )}
      </div>
    </DataTableCtx.Provider>
  );
}

// ─── Internal: Toolbar ─────────────────────────────────────────────────────────

interface ToolbarProps {
  searchQuery: string;
  onSearchChange: (v: string) => void;
  searchPlaceholder?: string | undefined;
  searchRef: React.Ref<HTMLInputElement>;
  hasSearch: boolean;
  plain: boolean;
  columnItems: { id: string; label: string; visible: boolean }[];
  onColumnToggle: (id: string) => void;
  actions?: React.ReactNode;
  quickFilters?: React.ReactNode;
  title?: React.ReactNode;
}

function DataTableToolbar({
  searchQuery,
  onSearchChange,
  searchPlaceholder,
  searchRef,
  hasSearch,
  columnItems,
  onColumnToggle,
  actions,
  quickFilters,
  title,
  plain,
}: ToolbarProps) {
  // `toArray` drops `false`, `null` and an empty list, so none of them leaves a gap behind.
  const hasFilters = React.Children.toArray(quickFilters).length > 0;
  const hasColumns = columnItems.length > 0;
  const hasRight = hasColumns || React.Children.toArray(actions).length > 0;
  if (!title && !hasSearch && !hasFilters && !hasRight) return null;

  return (
    <div
      data-slot="data-table-toolbar"
      className={cn(
        'flex flex-wrap items-center gap-2 px-4',
        plain ? 'min-h-8 pb-1' : 'min-h-[52px] border-b border-border-subtle py-2.5',
      )}
    >
      {title}
      {hasSearch && (
        <div className="relative w-full md:w-auto md:max-w-80 md:flex-[1_1_14rem]">
          <div className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-subtle">
            <Icon name="search" size="2xs" />
          </div>
          <input
            ref={searchRef}
            type="text"
            value={searchQuery}
            onChange={(e) => onSearchChange(e.target.value)}
            placeholder={searchPlaceholder ?? 'Search…'}
            aria-label={searchPlaceholder ?? 'Search'}
            className="h-8 pointer-coarse:min-h-10 w-full rounded-md border border-border-subtle bg-surface pl-8 pr-3 text-base md:text-sm text-foreground placeholder:text-subtle focus:outline-none focus:ring-1 focus:ring-accent"
          />
        </div>
      )}
      {hasFilters && (
        // The padding and the negative margin leave room for focus rings inside the scroll box.
        <div
          data-slot="data-table-filters"
          className="-m-1 flex min-w-0 max-w-full items-center gap-2 overflow-x-auto p-1 [&>*]:shrink-0 [&_select]:h-8 [&_select]:pointer-coarse:min-h-10"
        >
          {quickFilters}
        </div>
      )}
      {hasRight && (
        <div className="ml-auto flex max-w-full flex-wrap items-center gap-2 [&_select]:h-8 [&_select]:pointer-coarse:min-h-10">
          {hasColumns && <ColumnVisibilityToggle items={columnItems} onToggle={onColumnToggle} />}
          {actions}
        </div>
      )}
    </div>
  );
}

function ColumnVisibilityToggle({
  items,
  onToggle,
}: {
  items: { id: string; label: string; visible: boolean }[];
  onToggle: (id: string) => void;
}) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label="Choose columns"
          title="Columns"
          className="inline-flex size-8 pointer-coarse:size-10 items-center justify-center rounded-md border border-border-subtle bg-surface text-foreground transition-colors hover:bg-surface-elevated focus:outline-none focus:ring-1 focus:ring-accent"
        >
          <Icon name="settings-2" size="sm" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="end">
        <menu className="min-w-40 p-1.5 space-y-0.5">
          {items.map((item) => (
            <li key={item.id} className="list-none">
              <button
                type="button"
                onClick={() => onToggle(item.id)}
                className="pointer-coarse:min-h-10 flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-sm text-foreground transition-colors hover:bg-surface-elevated"
              >
                <span
                  className={cn(
                    'flex h-4 w-4 shrink-0 items-center justify-center rounded-sm border',
                    item.visible
                      ? 'border-accent bg-accent text-accent-foreground'
                      : 'border-control',
                  )}
                >
                  {item.visible && <Icon name="check" size="2xs" />}
                </span>
                {item.label}
              </button>
            </li>
          ))}
        </menu>
      </PopoverContent>
    </Popover>
  );
}

// ─── Internal: Header label ────────────────────────────────────────────────────

function HeaderInfo({ label, tooltip }: { label: string; tooltip: string }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          aria-label={`More information about ${label}`}
          className={cn(
            'inline-flex cursor-default text-subtle hover:text-foreground transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-accent rounded-sm',
            TOUCH_MARGIN,
          )}
        >
          <Icon name="info" size="2xs" />
        </button>
      </TooltipTrigger>
      <TooltipContent>{tooltip}</TooltipContent>
    </Tooltip>
  );
}

// The info control is a sibling of the sort button, never a child of it: a
// button inside a button is invalid HTML, and the inner click bubbles into a
// sort the user did not ask for.
function HeaderLabel({ label, tooltip }: { label: string; tooltip?: string | undefined }) {
  if (!tooltip) return <>{label}</>;
  return (
    <span className="inline-flex items-center gap-1">
      {label}
      <HeaderInfo label={label} tooltip={tooltip} />
    </span>
  );
}

// ─── Internal: Header row ──────────────────────────────────────────────────────

interface HeaderProps<TData> {
  columnDefs: DataTableColumn<TData>[];
  allColumnDefs: DataTableColumn<TData>[];
  sorting: SortingState;
  clientFilters: Record<string, Set<string>>;
  onSort: (id: string) => void;
  onToggleClientFilter: (colId: string, value: string) => void;
  onClearClientFilter: (colId: string) => void;
  pinnedColId: string | undefined;
  pinnedEndColId: string | undefined;
  overlap: { start: boolean; end: boolean };
}

function DataTableHeader<TData>({
  columnDefs,
  sorting,
  clientFilters,
  onSort,
  onToggleClientFilter,
  onClearClientFilter,
  pinnedColId,
  pinnedEndColId,
  overlap,
}: HeaderProps<TData>) {
  const { gridTemplateColumns } = React.useContext(DataTableCtx);

  return (
    <div
      role="row"
      className="sticky top-0 z-20 grid items-center border-b border-border-subtle bg-surface px-4 py-[9px] text-[13px] font-medium leading-snug text-muted"
      style={{ gridTemplateColumns, columnGap: '14px' }}
    >
      {columnDefs.map((col) => {
        const sortState = sorting.find((s) => s.id === col.id);
        const sortDir: 'asc' | 'desc' | null = sortState ? (sortState.desc ? 'desc' : 'asc') : null;

        const clientFilterSelected = clientFilters[col.id] ?? new Set<string>();
        const serverFilter =
          col.filter?.mode === 'server' ? (col.filter as DataTableServerFilter) : undefined;
        const filterSelected = serverFilter ? serverFilter.selected : clientFilterSelected;
        const filterActive = filterSelected.size > 0;

        const isPinned = col.id === pinnedColId;
        const isPinnedEnd = col.id === pinnedEndColId;
        const alignClass =
          col.align === 'right'
            ? 'justify-end text-right'
            : col.align === 'center'
              ? 'justify-center text-center'
              : '';

        const hasSort = col.sortable === true;
        const hasFilter = col.filter !== undefined;

        if (!hasSort && !hasFilter) {
          return (
            <span
              key={col.id}
              role="columnheader"
              className={cn(
                'min-w-0 overflow-hidden break-words',
                alignClass,
                isPinned &&
                  `${PINNED_FILL_HEADER} -ml-4 pl-4 sticky left-0 ${pinnedEdge('start', overlap.start)}`,
                isPinnedEnd &&
                  `${PINNED_FILL_HEADER} -mr-4 justify-center pl-2 pr-2 sticky right-0 ${pinnedEdge('end', overlap.end)}`,
              )}
            >
              <HeaderLabel label={col.header} tooltip={col.headerTooltip} />
            </span>
          );
        }

        return (
          <div
            key={col.id}
            role="columnheader"
            aria-sort={
              hasSort && sortDir ? (sortDir === 'asc' ? 'ascending' : 'descending') : undefined
            }
            className={cn(
              // Clipped sideways only: the buttons, their focus ring and their touch margin reach
              // into the row's own padding, so they need no taller header.
              'group/column flex min-w-0 items-center gap-1 overflow-x-clip break-words',
              alignClass,
              isPinned &&
                `${PINNED_FILL_HEADER} -ml-4 pl-4 sticky left-0 ${pinnedEdge('start', overlap.start)}`,
              isPinnedEnd &&
                `${PINNED_FILL_HEADER} -mr-4 justify-center pl-2 pr-2 sticky right-0 ${pinnedEdge('end', overlap.end)}`,
            )}
          >
            {hasSort && (
              <button
                type="button"
                onClick={() => onSort(col.id)}
                // A button resets the font; inherit the header row's so every title looks alike.
                className={cn(
                  'inline-flex items-center gap-1 rounded-sm [font:inherit] hover:text-foreground focus:outline-none focus-visible:ring-1 focus-visible:ring-accent',
                  // The arrow keeps its place while hidden, so it goes to the side the values do
                  // not line up on.
                  col.align === 'right' && 'flex-row-reverse',
                  TOUCH_MARGIN_Y,
                )}
                aria-label={`Sort by ${col.header}`}
              >
                {col.header}
                <SortIcon dir={sortDir} />
              </button>
            )}
            {hasSort && col.headerTooltip && (
              <HeaderInfo label={col.header} tooltip={col.headerTooltip} />
            )}
            {!hasSort && <HeaderLabel label={col.header} tooltip={col.headerTooltip} />}
            {hasFilter && (
              <FilterButton
                label={col.header}
                options={
                  col.filter!.mode === 'client'
                    ? (col.filter as DataTableClientFilter<TData>).options
                    : (col.filter as DataTableServerFilter).options
                }
                searchable={col.filter!.searchable}
                mono={col.filter!.mono}
                selected={filterSelected}
                active={filterActive}
                onToggle={(val) => {
                  if (col.filter?.mode === 'client') {
                    onToggleClientFilter(col.id, val);
                  } else if (col.filter?.mode === 'server') {
                    (col.filter as DataTableServerFilter).onToggle(val);
                  }
                }}
                onClear={() => {
                  if (col.filter?.mode === 'client') {
                    onClearClientFilter(col.id);
                  } else if (col.filter?.mode === 'server') {
                    (col.filter as DataTableServerFilter).onClear?.();
                  }
                }}
              />
            )}
          </div>
        );
      })}
    </div>
  );
}

// ─── Internal: Sort icon ───────────────────────────────────────────────────────

function SortIcon({ dir }: { dir: 'asc' | 'desc' | null }) {
  const name = dir === 'asc' ? 'arrow-up' : dir === 'desc' ? 'arrow-down' : 'arrow-up-down';
  return (
    <span
      data-slot="sort-icon"
      className={cn(
        'inline-flex shrink-0',
        // An idle arrow on every column is noise; it shows on the column being pointed at.
        dir === null &&
          'opacity-0 transition-opacity group-hover/column:opacity-100 group-focus-within/column:opacity-100 pointer-coarse:opacity-100',
      )}
    >
      <Icon name={name} size="2xs" />
    </span>
  );
}

// ─── Internal: Filter button ───────────────────────────────────────────────────

interface FilterButtonProps {
  /** The column's heading, which names the button. */
  label: string;
  options: DataTableFilterOption[];
  searchable?: boolean | undefined;
  mono?: boolean | undefined;
  selected: Set<string>;
  active: boolean;
  onToggle: (value: string) => void;
  onClear: () => void;
}

function FilterButton({
  label,
  options,
  searchable,
  mono,
  selected,
  active,
  onToggle,
  onClear,
}: FilterButtonProps) {
  const [query, setQuery] = React.useState('');
  const visibleOptions = React.useMemo(() => {
    const q = query.trim().toLowerCase();
    return q
      ? options.filter((o) => `${o.label}\n${o.keywords ?? ''}`.toLowerCase().includes(q))
      : options;
  }, [options, query]);

  return (
    <Popover onOpenChange={(open) => !open && setQuery('')}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={`Filter the ${label} column`}
          className={cn(
            '-my-1 inline-flex size-6 shrink-0 items-center justify-center rounded-sm transition-colors focus:outline-none focus-visible:ring-1 focus-visible:ring-accent',
            TOUCH_MARGIN,
            active
              ? 'text-accent bg-accent/10 hover:bg-accent/20'
              : 'text-subtle hover:text-foreground hover:bg-surface-elevated',
          )}
        >
          <Icon name="filter" size="2xs" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className={searchable ? 'w-80' : 'w-48'}>
        {searchable && (
          <div className="relative border-b border-border-subtle p-1.5">
            <div className="pointer-events-none absolute left-4 top-1/2 -translate-y-1/2 text-subtle">
              <Icon name="search" size="2xs" />
            </div>
            <input
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search…"
              aria-label="Search filter options"
              className="h-8 pointer-coarse:min-h-10 w-full rounded-md border border-border-subtle bg-surface pl-8 pr-3 text-base md:text-sm text-foreground placeholder:text-subtle focus:outline-none focus:ring-1 focus:ring-accent"
            />
          </div>
        )}
        <div
          role="group"
          aria-label="Filter options"
          className={cn('p-1.5 space-y-0.5', searchable && 'max-h-64 overflow-y-auto')}
        >
          {visibleOptions.length === 0 && (
            <div className="px-2 py-1.5 text-sm text-subtle">No matches</div>
          )}
          {visibleOptions.map((opt) => {
            const isSelected = selected.has(opt.value);
            return (
              <button
                key={opt.value}
                type="button"
                aria-pressed={isSelected}
                onClick={() => onToggle(opt.value)}
                className={cn(
                  'pointer-coarse:min-h-10 flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm text-foreground transition-colors hover:bg-surface-elevated',
                  mono && 'font-mono text-xs',
                )}
              >
                <span
                  className={cn(
                    'flex h-4 w-4 shrink-0 items-center justify-center rounded-sm border',
                    isSelected
                      ? 'border-accent bg-accent text-accent-foreground'
                      : 'border-control',
                  )}
                >
                  {isSelected && <Icon name="check" size="2xs" />}
                </span>
                {opt.dot && <span className={cn('h-2 w-2 shrink-0 rounded-full', opt.dot)} />}
                <span className="min-w-0 break-all">{opt.label}</span>
              </button>
            );
          })}
        </div>
        {active && (
          <div className="border-t border-border-subtle p-1.5">
            <button
              type="button"
              onClick={onClear}
              className="pointer-coarse:min-h-10 flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-sm text-subtle transition-colors hover:bg-surface-elevated"
            >
              Clear filter{selected.size > 1 ? ` (${selected.size})` : ''}
            </button>
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}

// ─── Internal: Next page, loaded on demand ─────────────────────────────────────

/** Next-page behaviour when rows load on demand. */
function useNextPage(
  pagination: DataTableProps<unknown>['pagination'],
  rowCount: number,
  page: number,
  pageSize: number,
  setPage: (page: number) => void,
  filterKey: string,
) {
  // The row count and the filters when more rows were asked for. The page turns once the count
  // grows, unless other filters have taken over by then.
  const [asked, setAsked] = React.useState<{ rows: number; filterKey: string } | null>(null);
  const more = pagination?.hasMore === true;
  const loading = pagination?.loadingMore === true;
  const onLastPage = (page + 1) * pageSize >= rowCount;

  React.useLayoutEffect(() => {
    if (asked === null) return;
    if (asked.filterKey !== filterKey) {
      setAsked(null);
    } else if (rowCount > asked.rows) {
      setPage(page + 1);
      setAsked(null);
    } else if (!loading) {
      setAsked(null);
    }
  }, [asked, filterKey, rowCount, loading, page, setPage]);

  function go() {
    if (!onLastPage) {
      setPage(page + 1);
      return;
    }
    setAsked({ rows: rowCount, filterKey });
    pagination?.onLoadMore?.();
  }

  // The footer shows once there is a second page, loaded or not.
  return {
    more,
    go,
    disabled: loading || (onLastPage && !more),
    footer: rowCount > pageSize || more,
  };
}

// ─── Internal: Pagination footer ───────────────────────────────────────────────

interface PaginationProps {
  from: number;
  to: number;
  total: number;
  /** More rows exist past `total`. */
  more: boolean;
  page: number;
  pageSize: number;
  pageSizeOptions: readonly number[];
  onPageChange: (page: number) => void;
  onNextPage: () => void;
  nextDisabled: boolean;
  onPageSizeChange: (size: number) => void;
  noun?: string;
}

function DataTablePagination({
  from,
  to,
  total,
  more,
  page,
  pageSize,
  pageSizeOptions,
  onPageChange,
  onNextPage,
  nextDisabled,
  onPageSizeChange,
  noun = 'rows',
}: PaginationProps) {
  return (
    <div className="flex items-center gap-3 border-t border-border-subtle px-4 py-[11px]">
      <span className="text-xs whitespace-nowrap text-subtle">
        {from}–{to} of {total}
        {more ? '+' : ''}
      </span>
      <span className="grow" />
      <span className="text-xs whitespace-nowrap text-subtle">Rows per page</span>
      <NativeSelect
        className="h-8 w-auto min-w-0 pl-2 py-0 text-xs"
        aria-label={`${noun} per page`}
        value={String(pageSize)}
        onChange={(e) => onPageSizeChange(Number(e.target.value))}
      >
        {pageSizeOptions.map((size) => (
          <option key={size} value={size}>
            {size}
          </option>
        ))}
      </NativeSelect>
      <Button
        variant="ghost"
        size="icon-sm"
        disabled={page === 0}
        aria-label="Previous page"
        onClick={() => onPageChange(page - 1)}
      >
        <Icon name="chevron-left" size="2xs" />
      </Button>
      <Button
        variant="ghost"
        size="icon-sm"
        disabled={nextDisabled}
        aria-label="Next page"
        onClick={onNextPage}
      >
        <Icon name="chevron-right" size="2xs" />
      </Button>
    </div>
  );
}
