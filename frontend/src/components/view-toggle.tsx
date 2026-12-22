/**
 * @tier 2 — App-level shared layout control (no keelgate domain knowledge). Used by: policy (roles,
 * grants), agents, mcp-gateway, skills.
 *
 * Switches a collection page between its card and table/list layouts: a two-option
 * `SegmentedControl` of icons.
 *
 * @promote-to-tier-1 if: a surface outside the dashboard needs it; it is a Hades candidate, which
 * needs human approval before any Hades change.
 */
import { Icon, SegmentedControl } from '@keelgate/hades';

export type ViewMode = 'cards' | 'list';

export interface ViewToggleProps {
  viewMode: ViewMode;
  onToggle: (mode: ViewMode) => void;
}

export function ViewToggle({ viewMode, onToggle }: ViewToggleProps) {
  return (
    <SegmentedControl
      aria-label="View"
      value={viewMode}
      onChange={(mode) => onToggle(mode as ViewMode)}
      options={[
        {
          value: 'cards',
          label: 'Card view',
          hideLabel: true,
          icon: <Icon name="layout-grid" size="2xs" />,
        },
        {
          value: 'list',
          label: 'List view',
          hideLabel: true,
          icon: <Icon name="list" size="2xs" />,
        },
      ]}
    />
  );
}
