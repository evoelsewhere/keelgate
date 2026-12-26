'use client';

/** @tier 3 — catalogs-scoped. How many skills and plugins there are, with previous and next past one page. */

import { Button, Icon, Stack, Text } from '@keelgate/hades';
import { useLibraryContext } from '../_context/library-context';
import { PAGE_SIZE, type LibraryPage } from '../_types';
import { plural } from './skill-format';

/** "20 skills, 5 plugins", or only the kind that the type filter leaves. */
function countWords({ items, total, kinds }: LibraryPage): string {
  if (total !== kinds.skill + kinds.plugin) return plural(total, items[0]?.kind ?? 'skill');
  const both = [
    ...(kinds.skill ? [plural(kinds.skill, 'skill')] : []),
    ...(kinds.plugin ? [plural(kinds.plugin, 'plugin')] : []),
  ];
  return both.join(', ');
}

export function LibraryPagination() {
  const { page: shown, status, goToPage } = useLibraryContext();
  const { items, offset, total } = shown;
  // The page on screen rather than the one loading: the range must match the rows shown.
  const page = Math.floor(offset / PAGE_SIZE) + 1;
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const from = items.length === 0 ? 0 : offset + 1;
  const to = items.length === 0 ? 0 : Math.min(total, from + items.length - 1);
  const loading = status === 'loading';

  if (pageCount === 1) {
    return (
      <Text size="caption" color="subtle" tabular>
        {countWords(shown)}
      </Text>
    );
  }

  return (
    <Stack direction="horizontal" align="center" justify="between" gap="cozy">
      <Text size="caption" color="subtle" tabular>
        {from}–{to} of {total}
      </Text>
      <Stack direction="horizontal" align="center" gap="tight">
        <Button
          variant="ghost"
          size="icon-sm"
          disabled={loading || page <= 1}
          aria-label="Previous page"
          onClick={() => goToPage(Math.min(page - 1, pageCount))}
        >
          <Icon name="chevron-left" size="2xs" />
        </Button>
        <Text size="caption" color="subtle" tabular>
          Page {Math.min(page, pageCount)} of {pageCount}
        </Text>
        <Button
          variant="ghost"
          size="icon-sm"
          disabled={loading || page >= pageCount}
          aria-label="Next page"
          onClick={() => goToPage(page + 1)}
        >
          <Icon name="chevron-right" size="2xs" />
        </Button>
      </Stack>
    </Stack>
  );
}
