export { PrincipalBadge, principalLabel } from './principal-badge';
export type { PrincipalBadgeProps, PrincipalType } from './principal-badge';

/** Maps an KeelgateStatus value to a labelled Badge with a status dot. */
export { StatusBadge } from './status-badge';
export type { StatusBadgeProps, KeelgateStatus } from './status-badge';

/** Syntax-highlighted keelgate scope chip (resource:path:action). */
export { ScopeChip } from './scope-chip';
export type { ScopeChipProps } from './scope-chip';
export { ScopeChipList } from './scope-chip-list';
export type { ScopeChipListProps } from './scope-chip-list';
export { useClampedRows, rowIndices } from './use-clamped-rows';
export { ClampedList } from './clamped-list';
export type { ClampedListProps } from './clamped-list';
export { scopeColumnFilter } from './scope-column-filter';

/** Tri-state scope selector grouped by resource type and server or connection, searchable by default. */
export { ScopePicker } from './scope-picker';
export type { ScopePickerProps } from './scope-picker';
export { toScopeOption, scopeOptionsFor } from './scope-option';
export type { ScopeOption } from './scope-option';

/**
 * Preference-backed DataTable. Requires PreferencesProvider (dashboard-scoped).
 * Default table component for the authenticated dashboard shell.
 */
export { SmartTable } from './smart-table';
export type {
  SmartTableProps,
  DataTableColumn,
  DataTableColumnFilter,
  DataTableClientFilter,
  DataTableServerFilter,
  DataTableFilterOption,
} from './smart-table';

export { EffectiveAccessPanel } from './effective-access-panel';
export { OptionRow, rowPress } from './option-row';
export type { OptionRowProps } from './option-row';
export { ModelPicker } from './model-picker';

/** Per-connection action grants as collapsible tri-state cards. */
export { ConnectionCards } from './connection-cards';

/** Each run state's status dot and label. */
export { RUN_STATE_DISPLAY } from './run-state';
export type { RunStateDisplay } from './run-state';

/** A disabled control's tooltip naming the missing permission. */
export { PermissionHint, permissionHintText } from './permission-hint';
export type { PermissionHintProps } from './permission-hint';

/** Card / list layout switch for collection pages. */
export { ViewToggle } from './view-toggle';
export type { ViewToggleProps, ViewMode } from './view-toggle';

/** The limits of a budget as switchable rows, laid out like the agent builder's Guardrails. */
export {
  BudgetLimitFields,
  EMPTY_BUDGET_LIMIT_VALUES,
  budgetFromLimitValues,
  budgetLimitProblem,
  budgetLimitValuesFrom,
  budgetLimitsAnyOn,
} from './budget-limit-fields';
export type {
  BudgetLimitFieldsProps,
  BudgetLimitMode,
  BudgetLimitValues,
  BudgetLimits,
} from './budget-limit-fields';

/** Marks items declared in the configuration repository, and pages that are read-only because of it. */
export { ManagedInGitBadge, ManagedInGitCallout, ManagedInGitNotice } from './managed-in-git';
export type {
  ManagedInGitBadgeProps,
  ManagedInGitCalloutProps,
  ManagedInGitNoticeProps,
} from './managed-in-git';

/** The Marketplace a skill comes from, as a pill. */
export { MarketplaceBadge } from './marketplace-badge';

/** The person's tenants as a pickable list, and the hook that tracks a switch starting. */
export { NO_TENANTS_MATCH, TenantList, useTenantSearch, useTenantSwitch } from './tenant-list';
export type { TenantListProps } from './tenant-list';

/** Markdown instructions in Hades text, and the line height its code blocks share with a Raw view. */
export { CODE_LINE_HEIGHT, InstructionsMarkdown } from './instructions-markdown';

/** Markdown in a card with Rendered and Raw views, Copy and a fading clamp. */
export { ClampedMarkdownCard, RawMarkdown } from './clamped-markdown-card';
export type { ClampedMarkdownCardProps } from './clamped-markdown-card';

/** Chips linking to what started a run: one per delivery, the rest behind "+N". */
export {
  PROVIDER_ICON,
  PROVIDER_NAME,
  RunSourceChips,
  sourceIcon,
  sourceKey,
  sourceOrigin,
} from './run-source-chips';
export type { RunSourceChipsProps } from './run-source-chips';

/** A run's state as one icon. */
export { RunStateIcon } from './run-state-icon';
export type { RunStateIconProps } from './run-state-icon';

/** Who started a run as one round mark: a person's initials or the trigger kind's icon. */
export { StarterMark, triggerKindIcon } from './starter-mark';
export type { StarterMarkProps, StarterMarkRun } from './starter-mark';

/** An integration provider's mark in a tile, with the provider's label and account noun. */
export { Branded, BrandMark, brandIcon, ModelMark } from './brand-mark';
export type { BrandedProps, BrandMarkProps, ModelMarkProps } from './brand-mark';
export { ACCOUNT_KIND, PROVIDER_LABEL, ProviderLogo } from './provider-logo';
export type { ProviderLogoProps } from './provider-logo';

/** A small link to the Integration that owns a connection, MCP server or trigger source. */
export {
  adapterProvider,
  IntegrationMark,
  isIntegrationProvider,
  readIntegrationsList,
  useIntegrationSummaries,
} from './integration-mark';
export type { IntegrationSummary } from './integration-mark';

/** Narrow-screen row card and the media query that decides between it and a table. */
export { RecordCard, RecordCardList } from './record-card';
export type { RecordCardProps, RecordCardField } from './record-card';
export { useIsDesktop } from './use-is-desktop';

/** Dates and "4m ago" in the reader's time zone, without a difference between server and browser. */
export { useRunQueue } from './use-run-queue';
export type { RunQueue } from './use-run-queue';
export { LocalTime, RenderedAtProvider, TimeAgo, useNow, useTimeZone } from './local-time';

/** The title, description and wrapping actions every dashboard page opens with. */
export { PageHeader } from './page-header';
export type { PageHeaderProps, PageFact } from './page-header';

/** Viewport-width hooks for a page that swaps a whole view, such as a table for cards, on narrow screens. */
export {
  TABLE_BREAKPOINT,
  WIDE_BREAKPOINT,
  useFitsTable,
  useIsWide,
  useMediaQuery,
  useMinWidth,
} from './use-media-query';

/** The narrow form of a table: the table's search above one `RecordCard` per row. */
export { RecordList } from './record-list';
export type { RecordListProps } from './record-list';

/** A row action's icon: on hover with a pointer, always on a touch screen. */
export { RowActionIcon } from './row-action-icon';
export type { RowActionIconProps } from './row-action-icon';

/** A row of controls wider than its container, scrolling inside its own box. */
export { ScrollRow } from './scroll-row';

/** Storybook frames at the phone and tablet widths. */
export { PHONE, STORY_VIEWPORTS, TABLET } from './story-viewports';

/** The product mark as inline SVG, for places that need it without its tile. */
export { KeelgateMark, keelgateMarkWidth } from './keelgate-mark';
export type { KeelgateMarkProps } from './keelgate-mark';

/** An agent as a small object character, its shape and colour derived from its slug. */
export { AgentAvatar } from './agent-avatar';
export type { AgentAvatarProps } from './agent-avatar';
export {
  AGENT_AVATAR_STATE,
  RUN_AVATAR_STATE,
  agentAvatarLook,
  isAgentBusy,
} from './agent-avatar-look';
export type { AgentAvatarLook, AgentAvatarShape, AgentAvatarState } from './agent-avatar-look';

/** The connections, MCP servers and OAuth clients added in the console. */
export { DeleteItemDialog } from './delete-item-dialog';
export type { DeleteItemDialogProps } from './delete-item-dialog';
export { HeaderRows, headerRow } from './header-rows';
export type { HeaderRow, HeaderRowsProps } from './header-rows';
export { ItemStateWords } from './item-state-words';
export { MoreSettings } from './more-settings';
export { useRefreshWhileConnecting } from './use-refresh-while-connecting';

/** An environment's software as short chips. */
export { SoftwareChips, softwareName } from './software-chips';
export type { SoftwareChipsProps } from './software-chips';

/** The link of a row that opens as a whole, and the controls that stand above it. */
export { AboveRowLink, RowLink } from './row-link';
export type { RowLinkProps } from './row-link';
