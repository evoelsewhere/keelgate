'use client';

/** @tier 1 — Zero keelgate domain knowledge. The grouped items MentionField offers. */

import * as React from 'react';
import { ComboboxEmpty, ComboboxGroup, ComboboxItem, ComboboxList } from '../combobox';
import { Icon, type IconName } from '../icon';

export interface MentionItem {
  /** The caller's key, unique across groups. */
  id: string;
  label: string;
  detail?: string | undefined;
  icon?: IconName | undefined;
  /** Why the item cannot be picked. It is listed, disabled, with the reason. */
  unavailable?: string | undefined;
}

export interface MentionGroup {
  id: string;
  heading: string;
  items: MentionItem[];
  /** Why the group may be missing items. */
  notice?: string | undefined;
}

export interface MentionResults {
  /** The search these groups answer; null before the first answer. */
  query: string | null;
  groups: MentionGroup[];
  loading: boolean;
  failed: boolean;
}

export const pickable = (groups: MentionGroup[]) =>
  groups.flatMap((g) => g.items).filter((item) => !item.unavailable);

/** What a screen reader hears about the list. */
export function resultsText({ groups, loading, failed }: MentionResults): string {
  if (failed) return 'The search failed.';
  const count = groups.reduce((n, g) => n + g.items.length, 0);
  if (loading && count === 0) return 'Searching.';
  return count === 0 ? 'No results.' : `${count} ${count === 1 ? 'result' : 'results'}.`;
}

const Note = ({ children }: { children: React.ReactNode }) => (
  <div data-slot="mention-note" className="px-2 py-1.5 text-xs text-subtle">
    {children}
  </div>
);

export const MentionList = React.forwardRef<
  HTMLDivElement,
  {
    id?: string | undefined;
    label: string;
    results: MentionResults;
    onPick: (item: MentionItem) => void;
  }
>(({ id, label, results, onPick }, ref) => {
  const { groups, loading, failed } = results;
  const empty = groups.every((g) => g.items.length === 0 && !g.notice);
  return (
    <ComboboxList ref={ref} {...(id && { id })} label={label}>
      {failed ? (
        <Note>The search failed. Type to try again.</Note>
      ) : loading && empty ? (
        <Note>Searching…</Note>
      ) : (
        <ComboboxEmpty>No results.</ComboboxEmpty>
      )}
      {groups.map((group) =>
        group.items.length === 0 && !group.notice ? null : (
          <ComboboxGroup key={group.id} value={group.id} heading={group.heading}>
            {group.items.map((item) => (
              <ComboboxItem
                key={item.id}
                value={item.id}
                disabled={!!item.unavailable}
                onSelect={() => onPick(item)}
              >
                {item.icon && <Icon name={item.icon} size="2xs" color="muted" shrink={false} />}
                <span className="flex min-w-0 flex-1 flex-col md:flex-row md:items-baseline md:gap-2">
                  <span className="truncate">{item.label}</span>
                  <span className="min-w-0 truncate text-xs text-subtle md:flex-1">
                    {item.unavailable ?? item.detail}
                  </span>
                </span>
              </ComboboxItem>
            ))}
            {group.notice && <Note>{group.notice}</Note>}
          </ComboboxGroup>
        ),
      )}
    </ComboboxList>
  );
});
MentionList.displayName = 'MentionList';
