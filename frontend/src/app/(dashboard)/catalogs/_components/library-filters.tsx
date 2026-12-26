'use client';

/**
 * @tier 3 — catalogs-scoped. What narrows the library: a search over both kinds, the type, the
 * source and who has it. Every choice says how many it would show.
 */

import type { ReactNode } from 'react';
import Link from 'next/link';
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Input,
  SegmentedControl,
  Separator,
  Stack,
  Text,
} from '@keelgate/hades';
import { ScrollRow, useIsWide } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useLibraryContext } from '../_context/library-context';
import {
  MIN_SEARCH_LENGTH,
  searchLength,
  type LibraryBrowse,
  type LibraryPage,
  type LibraryShow,
} from '../_types';
import { sourceNamed, type NamedSource } from '../_utils/source-names';

/** A long list of sources scrolls in the menu, which stays on the screen. */
const MENU = {
  minWidth: '16rem',
  maxWidth: 'min(24rem, calc(100vw - 2rem))',
  maxHeight: 'min(24rem, var(--radix-dropdown-menu-content-available-height))',
  overflowY: 'auto',
} as const;

/** One choice of several, as a radio button of the menu: its name, a note and its number. */
function Choice({
  chosen,
  onChoose,
  label,
  note,
  count,
}: {
  chosen: boolean;
  onChoose: () => void;
  label: string;
  note?: ReactNode;
  count?: number;
}) {
  return (
    <DropdownMenuItem role="menuitemradio" aria-checked={chosen} onSelect={onChoose}>
      {/* It keeps its room when it is not shown, so that the names line up. */}
      <Stack shrink={false} style={{ visibility: chosen ? 'visible' : 'hidden' }}>
        <Icon name="check" size="2xs" label="" />
      </Stack>
      <Stack grow minWidth="none">
        <Text as="span" size="supporting" style={{ overflowWrap: 'anywhere' }}>
          {label}
        </Text>
      </Stack>
      {note}
      {count !== undefined && (
        <Text as="span" size="caption" color="subtle" tabular>
          {count}
        </Text>
      )}
    </DropdownMenuItem>
  );
}

function FilterMenu({
  label,
  words,
  children,
}: {
  /** What the menu filters by, for a screen reader. */
  label: string;
  /** What is chosen, on the button. */
  words: string;
  children: ReactNode;
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm" aria-label={`${label}, ${words}`}>
          <Text as="span" size="supporting" truncate style={{ maxWidth: '14rem' }}>
            {words}
          </Text>
          <Icon name="chevron-down" size="2xs" label="" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent aria-label={label} style={MENU}>
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

const accentNote = (words: string) => (
  <Text as="span" size="caption" color="accent" style={{ whiteSpace: 'nowrap' }}>
    {words}
  </Text>
);
const errorNote = (words: string) => (
  <Text as="span" size="caption" color="status-error" style={{ whiteSpace: 'nowrap' }}>
    {words}
  </Text>
);

function SourceFilter({ sources }: { sources: NamedSource[] }) {
  const { browse, page, filter } = useLibraryContext();
  const chosen = browse.source && sourceNamed(sources, browse.source).label;
  // What the page counts and the list of sources does not have still gets its row.
  const listed = [
    ...sources,
    ...Object.keys(page.sources)
      .filter((slug) => !sources.some((s) => s.slug === slug))
      .map((slug) => sourceNamed(sources, slug)),
  ];
  const all = Object.values(page.sources).reduce((sum, n) => sum + n, 0);
  const unread = (slug: string) => page.failures.some((f) => f.source === slug);
  return (
    <FilterMenu label="Filter by source" words={chosen ? `Source: ${chosen}` : 'Source: all'}>
      <Choice
        chosen={!browse.source}
        onChoose={() => filter({ source: '' })}
        label="All sources"
        count={all}
      />
      {listed.map((s) => (
        <Choice
          key={s.slug}
          chosen={browse.source === s.slug}
          onChoose={() => filter({ source: s.slug })}
          label={s.label}
          {...(unread(s.slug)
            ? { note: errorNote('Did not load') }
            : {
                count: page.sources[s.slug] ?? 0,
                ...(s.updateAvailable && { note: accentNote('Update available') }),
              })}
        />
      ))}
      <Stack paddingBlock="tight">
        <Separator />
      </Stack>
      <DropdownMenuItem asChild>
        <Link href={APP_ROUTES.catalogs.sources}>Manage sources</Link>
      </DropdownMenuItem>
    </FilterMenu>
  );
}

const SHOW_WORDS: Record<LibraryShow, { button: string; choice: string }> = {
  '': { button: 'Used by: any', choice: 'Any' },
  used: { button: 'Used by an agent', choice: 'Used by an agent' },
  unused: { button: 'Used by no agent', choice: 'Used by no agent' },
  favourites: { button: 'Your favourites', choice: 'Your favourites' },
};

function ShowFilter() {
  const { browse, page, filter } = useLibraryContext();
  // An address can ask for what cannot be answered now, so the choice made always stays listed.
  const choices = (Object.keys(SHOW_WORDS) as LibraryShow[]).filter(
    (show) => page.usageKnown || !['used', 'unused'].includes(show) || browse.show === show,
  );
  return (
    <FilterMenu label="Filter by use" words={SHOW_WORDS[browse.show].button}>
      {choices.map((show) => (
        <Choice
          key={show}
          chosen={browse.show === show}
          onChoose={() => filter({ show })}
          label={SHOW_WORDS[show].choice}
        />
      ))}
    </FilterMenu>
  );
}

const kindOptions = ({ kinds }: LibraryPage) => [
  { value: 'all', label: 'All', count: kinds.skill + kinds.plugin },
  { value: 'skill', label: 'Skills', count: kinds.skill },
  { value: 'plugin', label: 'Plugins', count: kinds.plugin },
];

export function LibraryFilters({ sources }: { sources: NamedSource[] }) {
  const { browse, page, filter, searchText, setSearchText } = useLibraryContext();
  const wide = useIsWide();
  const typed = searchLength(searchText);
  return (
    <Stack gap="tight" role="search" aria-label="Skills and plugins">
      <Stack
        direction={{ base: 'vertical', md: 'horizontal' }}
        {...(wide && { align: 'center' as const, wrap: true })}
        gap="snug"
        minWidth="none"
      >
        <Stack style={wide ? { width: '18rem', flexShrink: 0 } : undefined}>
          <Input
            type="search"
            placeholder="Search skills and plugins"
            aria-label="Search skills and plugins"
            value={searchText}
            onChange={(event) => setSearchText(event.target.value)}
            startAdornment={<Icon name="search" size="2xs" label="" />}
          />
        </Stack>
        <ScrollRow>
          <SegmentedControl
            aria-label="Filter by type"
            value={browse.kind || 'all'}
            onChange={(value) =>
              filter({ kind: value === 'all' ? '' : (value as LibraryBrowse['kind']) })
            }
            options={kindOptions(page)}
          />
        </ScrollRow>
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <SourceFilter sources={sources} />
          <ShowFilter />
        </Stack>
      </Stack>
      {typed > 0 && typed < MIN_SEARCH_LENGTH && (
        <Text size="caption" color="subtle">
          Type at least {MIN_SEARCH_LENGTH} characters to search.
        </Text>
      )}
    </Stack>
  );
}
