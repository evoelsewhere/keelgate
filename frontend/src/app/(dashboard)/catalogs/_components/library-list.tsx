'use client';

/**
 * @tier 3 — catalogs-scoped. The skills and plugins of this page of the library: a table where the
 * columns fit, and rows below that. A row opens its skill or plugin.
 */

import { useMemo } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Badge,
  Button,
  DataTable,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Stack,
  Text,
  useCopy,
  type DataTableColumn,
} from '@keelgate/hades';
import { RecordCard, RecordCardList, useFitsTable, useMinWidth } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useLibraryContext } from '../_context/library-context';
import { WHOLE_LIBRARY, itemHref, skillKey, type LibraryItem } from '../_types';
import { sourceNamed, type NamedSource } from '../_utils/source-names';
import { holdsLine, pluginStates } from './plugin-words';
import { clampLines, FavouriteButton } from './skill-chips';
import { StateLine } from './state-line';

/** Agents named before the rest are only counted. */
const NAMED_AGENTS = 2;

const nameList = (all: { name: string }[]) => all.map(({ name }) => name).join(', ');

/** "Code Reviewer, Builder +1" over the bundles that bring it. */
function UsedBy({ item }: { item: LibraryItem }) {
  const { agents, bundles } = item;
  const through = bundles && nameList(bundles);
  const more = (agents?.length ?? 0) - NAMED_AGENTS;
  return (
    <Stack gap="tight" minWidth="none">
      {agents?.length ? (
        <Stack direction="horizontal" align="baseline" gap="tight" minWidth="none">
          <Text size="supporting" truncate title={nameList(agents)}>
            {nameList(agents.slice(0, NAMED_AGENTS))}
          </Text>
          {more > 0 && (
            <Text size="caption" color="subtle" aria-label={`and ${more} more`}>
              +{more}
            </Text>
          )}
        </Stack>
      ) : (
        <Text size="supporting" color="subtle">
          {agents ? 'No agent yet' : 'Unknown'}
        </Text>
      )}
      {through && (
        <Text size="caption" color="subtle" truncate title={through}>
          In {through}
        </Text>
      )}
    </Stack>
  );
}

function TypeBadge({ kind }: Pick<LibraryItem, 'kind'>) {
  return (
    <Stack direction="horizontal">
      <Badge variant={kind === 'plugin' ? 'outline' : 'secondary'} size="sm">
        {kind === 'plugin' ? 'Plugin' : 'Skill'}
      </Badge>
    </Stack>
  );
}

function From({ source }: { source: NamedSource }) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <Text size="supporting" color="muted" truncate title={source.label}>
        {source.label}
      </Text>
      {source.internal && (
        <Badge variant="secondary" size="sm">
          Internal
        </Badge>
      )}
    </Stack>
  );
}

/** What it is for, what a plugin brings, and what of the plugin waits for a person. */
function About({ item, lines }: { item: LibraryItem; lines: number }) {
  const holds = item.kind === 'plugin' && holdsLine(item.plugin.counts);
  return (
    <Stack gap="tight" minWidth="none">
      {item.description && (
        <Text
          size="caption"
          color="muted"
          title={item.description}
          style={{ ...clampLines(lines), overflowWrap: 'anywhere' }}
        >
          {item.description}
        </Text>
      )}
      {holds && (
        <Text size="caption" color="muted">
          Brings {holds}.
        </Text>
      )}
      {item.kind === 'plugin' &&
        pluginStates(item.plugin).map((state) => (
          <StateLine key={state.words} status={state.status}>
            {state.words}
          </StateLine>
        ))}
    </Stack>
  );
}

function RowActions({ item }: { item: LibraryItem }) {
  const { favourites, toggleFavourite } = useLibraryContext();
  const key = item.kind === 'skill' ? skillKey(item.skill) : null;
  const link = itemHref(item, WHOLE_LIBRARY);
  // Only read on a press; the server render never copies.
  const { status, copy } = useCopy(
    typeof window === 'undefined' ? link : `${window.location.origin}${link}`,
  );
  return (
    // The row opens on a press. One in here, the menu's too, does its own work only.
    <Stack
      direction="horizontal"
      align="center"
      justify="end"
      gap="none"
      // A plugin has no heart; the menus of the rows still stand under each other.
      style={{ minWidth: '5rem' }}
      onClick={(event) => event.stopPropagation()}
    >
      {key !== null && (
        <FavouriteButton favourite={favourites.has(key)} onToggle={() => toggleFavourite(key)} />
      )}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={`More actions for ${item.title}`}>
            <Icon name="more-horizontal" size="2xs" label="" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem
            onSelect={(event) => {
              // The menu stays open to say that it was done.
              event.preventDefault();
              void copy();
            }}
          >
            <Text as="span" size="supporting" role="status">
              {status === 'copied' ? 'Link copied' : 'Copy link'}
            </Text>
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <Link href={APP_ROUTES.catalogs.source(item.source)}>Open its source</Link>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </Stack>
  );
}

const openLabel = (item: LibraryItem) => `Open ${item.title}`;

export function LibraryList({ sources }: { sources: NamedSource[] }) {
  const { page, browse } = useLibraryContext();
  const router = useRouter();
  const wide = useFitsTable();
  // A second line of description where one line would be too short to say anything.
  const lines = useMinWidth(1440) ? 1 : 2;
  const open = (item: LibraryItem) => router.push(itemHref(item, browse));

  const columns = useMemo<DataTableColumn<LibraryItem>[]>(
    () => [
      {
        id: 'name',
        header: 'Name',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '16rem',
        wrap: true,
        locked: true,
        cell: (item) => (
          <Stack gap="tight" minWidth="none">
            <Text size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
              {item.title}
            </Text>
            <About item={item} lines={lines} />
          </Stack>
        ),
      },
      {
        id: 'type',
        header: 'Type',
        gridWidth: '5rem',
        cell: (item) => <TypeBadge kind={item.kind} />,
      },
      {
        id: 'from',
        header: 'From',
        gridWidth: '13rem',
        minWidth: '9rem',
        cell: (item) => <From source={sourceNamed(sources, item.source)} />,
      },
      {
        id: 'used-by',
        header: 'Used by',
        gridWidth: '13rem',
        minWidth: '9rem',
        cell: (item) => <UsedBy item={item} />,
      },
      {
        id: 'actions',
        header: '',
        gridWidth: '6rem',
        align: 'right',
        locked: true,
        pinEnd: true,
        cell: (item) => <RowActions item={item} />,
      },
    ],
    [sources, lines],
  );

  if (wide) {
    return (
      <DataTable
        data={page.items}
        columns={columns}
        getRowKey={(item) => item.key}
        noun="skills and plugins"
        onRowClick={open}
        rowLabel={openLabel}
        columnToggle={false}
      />
    );
  }
  return (
    <RecordCardList>
      {page.items.map((item) => (
        <RecordCard
          key={item.key}
          title={item.title}
          label={openLabel(item)}
          onClick={() => open(item)}
          trailing={<RowActions item={item} />}
          subtitle={
            <Stack gap="snug" minWidth="none">
              <About item={item} lines={2} />
              <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
                <TypeBadge kind={item.kind} />
                <From source={sourceNamed(sources, item.source)} />
              </Stack>
              <UsedBy item={item} />
            </Stack>
          }
        />
      ))}
    </RecordCardList>
  );
}
