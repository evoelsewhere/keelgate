'use client';

/**
 * @tier 3 — catalogs-scoped. The pages that share the Catalogs address: the skills with their chips,
 * search and results, the plugins, the bundles and the sources. The top bar goes between them.
 */

import { useState } from 'react';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { Button, EmptyState, Icon, Input, SegmentedControl, Stack, Text } from '@keelgate/hades';
import { PageHeader, ScrollRow, ViewToggle, useIsWide, type ViewMode } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { useBundlesContext } from '../_context/bundles-context';
import { useSkillsContext } from '../_context/skills-context';
import { useLoaded } from '../_hooks/use-loaded';
import { fetchPlugins } from '../_services/plugins-api';
import { fetchSources } from '../_services/sources-api';
import {
  BUNDLES_WRITE_SCOPE,
  MIN_SEARCH_LENGTH,
  SKILLS_WRITE_SCOPE,
  browseQuery,
  marketplaceLabel,
  searchLength,
  toTab,
  type SkillsTab,
} from '../_types';
import { AddSkillsDialog } from './add-skills-dialog';
import { BundleTable } from './bundle-table';
import { BundleWizard } from './bundle-wizard';
import { SkillGrid } from './skill-grid';
import { SkillList } from './skill-list';
import { SkillsPagination } from './skills-pagination';
import { SkillsResultsSkeleton } from './skills-results-skeleton';
import { SourcesTab } from './sources-tab';
import { LoadErrorAlert, MarketplaceFailures } from './load-error-alert';
import { PluginsTab } from './plugins-tab';

/** What the page the address holds is called, and is for. */
const HEADINGS: Record<SkillsTab, { title: string; description: string }> = {
  catalog: { title: 'Skills', description: 'What your agents can learn to do.' },
  plugins: { title: 'Plugins', description: 'Skills and tools that come as one package.' },
  bundles: { title: 'Bundles', description: 'Sets of skills and plugins to give to an agent.' },
  sources: { title: 'Sources', description: 'The repositories that skills and plugins come from.' },
};

export function SkillsPage() {
  const { marketplaces, browse } = useSkillsContext();
  const { bundles } = useBundlesContext();
  const plugins = useLoaded(fetchPlugins);
  const sources = useLoaded(fetchSources);
  const canWrite = useHasScope(BUNDLES_WRITE_SCOPE);
  const router = useRouter();
  const isDesktop = useIsWide();
  // The URL holds the tab; Next syncs replaceState into useSearchParams without a server request.
  const params = useSearchParams();
  const tab = toTab(params?.get('tab'));
  // `?add=owner/repo` opens the dialog on that repository.
  const addAddress = params?.get('add');
  const [creating, setCreating] = useState(false);
  const [adding, setAdding] = useState(false);
  const mayAdd = useHasScope(SKILLS_WRITE_SCOPE);
  const locked = useTenantLocked();
  const canAdd = mayAdd && !locked;
  const known = !browse.marketplace || marketplaces.some((m) => m.slug === browse.marketplace);
  const counts = marketplaces.map((m) => m.skillCount);
  // Every Marketplace's skills, or null while any list is still unread.
  const allSkills = counts.every((count) => count !== null)
    ? counts.reduce<number>((sum, count) => sum + (count ?? 0), 0)
    : null;

  // Writes the address again without `add`, so a reload does not reopen the dialog.
  const forgetAdd = () => {
    window.history.replaceState(null, '', `${APP_ROUTES.catalogs.root}${browseQuery(browse, tab)}`);
  };
  const addSkills = (variant: 'default' | 'outline') => (
    <Button variant={variant} size={isDesktop ? 'sm' : 'lg'} onClick={() => setAdding(true)}>
      <Icon name="plus" size="xs" />
      Add to catalogs
    </Button>
  );
  // One blue button: a new bundle on the Bundles tab, else adding skills.
  const bundlesFirst = tab === 'bundles' || !canAdd;
  // With no bundle the Bundles tab's empty state offers it, so it shows once.
  const offersBundle =
    canWrite && marketplaces.length > 0 && !(tab === 'bundles' && bundles.length === 0);
  const newBundle = (
    <Button
      variant={bundlesFirst ? 'default' : 'outline'}
      size={isDesktop ? 'sm' : 'lg'}
      onClick={() => setCreating(true)}
    >
      <Icon name="plus" size="xs" />
      New bundle
    </Button>
  );

  return (
    <Stack gap="comfortable">
      <PageHeader
        {...HEADINGS[tab]}
        {...(bundlesFirst
          ? {
              ...(offersBundle && { primaryAction: newBundle }),
              ...(canAdd && { actions: addSkills('outline') }),
            }
          : {
              primaryAction: addSkills('default'),
              ...(offersBundle && { actions: newBundle }),
            })}
      />
      {tab === 'catalog' && (
        <Stack gap="comfortable">
          {marketplaces.length === 0 ? (
            <NoMarketplaces canAdd={canAdd} />
          ) : !known ? (
            <EmptyState
              icon="box"
              title="Marketplace not found"
              description="No marketplace matches this address."
              action={
                <Button asChild variant="outline" size="sm">
                  <Link href={APP_ROUTES.catalogs.root}>Show all skills</Link>
                </Button>
              }
            />
          ) : (
            <Browse allSkills={allSkills} />
          )}
        </Stack>
      )}
      {tab === 'plugins' && (
        <PluginsTab plugins={plugins} add={canAdd ? addSkills('outline') : undefined} />
      )}
      {tab === 'bundles' && <BundleTable newBundle={canWrite ? newBundle : undefined} />}
      {tab === 'sources' && (
        <SourcesTab sources={sources} add={canAdd ? addSkills('outline') : undefined} />
      )}
      {(adding || (!!addAddress && canAdd)) && (
        <AddSkillsDialog
          {...(addAddress && { initialAddress: addAddress })}
          onClose={() => {
            setAdding(false);
            if (addAddress) forgetAdd();
          }}
        />
      )}
      {creating && (
        <BundleWizard
          marketplaces={marketplaces}
          onClose={() => setCreating(false)}
          onSaved={(b) => router.push(APP_ROUTES.catalogs.bundle(b.slug))}
        />
      )}
    </Stack>
  );
}

function Browse({ allSkills }: { allSkills: number | null }) {
  const {
    marketplaces,
    browse,
    skills,
    total,
    status,
    error,
    failures,
    favourites,
    selectChip,
    retry,
    searchText,
    setSearchText,
  } = useSkillsContext();
  const [preferredView, setView] = useState<ViewMode>('list');
  // A phone has one view, so it has no toggle.
  const isDesktop = useIsWide();
  const view: ViewMode = isDesktop ? preferredView : 'list';
  // One choice among all skills, one Marketplace's and the favourites.
  const chips = [
    { value: 'all', label: 'All', count: allSkills },
    ...marketplaces.map((m) => ({
      value: m.slug,
      label: marketplaceLabel(m),
      count: m.skillCount,
    })),
    { value: 'favourites', label: 'Favourites', count: favourites.size },
  ].map(({ count, ...chip }) => ({ ...chip, ...(count !== null && { count }) }));
  const chip = browse.favourites ? 'favourites' : browse.marketplace || 'all';
  const selectValue = (value: string) =>
    selectChip(value === 'favourites' ? null : value === 'all' ? '' : value);
  // The search stays while it matches nothing, to let it change.
  const searchable = total > 0 || !!browse.search;
  const typed = searchLength(searchText);

  return (
    <>
      <Stack gap="tight">
        <Stack
          direction={{ base: 'vertical', md: 'horizontal' }}
          {...(isDesktop && { align: 'center' as const })}
          justify="between"
          gap="snug"
        >
          <Stack
            direction={{ base: 'vertical', md: 'horizontal' }}
            {...(isDesktop && { align: 'center' as const })}
            gap="snug"
            minWidth="none"
          >
            {searchable && (
              <Stack style={isDesktop ? { width: '16rem', flexShrink: 0 } : undefined}>
                <Input
                  placeholder="Search skills…"
                  aria-label="Search skills"
                  value={searchText}
                  onChange={(event) => setSearchText(event.target.value)}
                  startAdornment={<Icon name="search" size="2xs" label="" />}
                />
              </Stack>
            )}
            {/* One row that scrolls in its own box, however many Marketplaces there are. */}
            <ScrollRow>
              <SegmentedControl
                aria-label="Filter by marketplace"
                value={chip}
                onChange={selectValue}
                options={chips}
              />
            </ScrollRow>
          </Stack>
          {isDesktop && searchable && <ViewToggle viewMode={view} onToggle={setView} />}
        </Stack>
        {typed > 0 && typed < MIN_SEARCH_LENGTH && (
          <Text size="caption" color="subtle">
            Type at least {MIN_SEARCH_LENGTH} characters to search.
          </Text>
        )}
      </Stack>

      <MarketplaceFailures failures={failures} marketplaces={marketplaces} retry={retry} />

      {error ? (
        <LoadErrorAlert error={error} onRetry={retry} />
      ) : status === 'loading' && skills.length === 0 ? (
        <SkillsResultsSkeleton />
      ) : !searchable ? (
        <NoSkills />
      ) : total === 0 ? (
        <NoMatches />
      ) : (
        <Stack gap="comfortable">
          {view === 'cards' ? <SkillGrid /> : <SkillList />}
          <SkillsPagination />
        </Stack>
      )}
    </>
  );
}

/** The Marketplace list is empty, or could not load; a retry reloads the page. */
function NoMarketplaces({ canAdd }: { canAdd: boolean }) {
  const { error } = useSkillsContext();

  if (error) return <LoadErrorAlert error={error} />;
  return (
    <EmptyState
      icon="box"
      title="No marketplaces yet"
      description={
        canAdd
          ? 'Add them from a marketplace, a repository or an upload. Plugins come whole.'
          : 'An admin adds them from a marketplace, a repository or an upload.'
      }
    />
  );
}

function NoSkills() {
  const { browse } = useSkillsContext();
  return browse.favourites ? (
    <EmptyState
      icon="heart"
      title="No favourite skills"
      description="Select the heart on a skill to keep it here."
    />
  ) : (
    <EmptyState
      icon="box"
      title={browse.marketplace ? 'No skills in this marketplace' : 'No skills yet'}
      description={
        browse.marketplace
          ? 'This marketplace has no skills that you can view.'
          : 'Your marketplaces have no skills that you can view.'
      }
    />
  );
}

function NoMatches() {
  const { clearSearch } = useSkillsContext();
  return (
    <EmptyState
      icon="search"
      title="No skills match your search"
      description="Try a broader search, or clear the search."
      action={
        <Button variant="outline" size="sm" onClick={clearSearch}>
          Clear search
        </Button>
      }
    />
  );
}
