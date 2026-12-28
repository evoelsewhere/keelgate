'use client';

/**
 * @tier 3 — skills/drafts-scoped. A preview as a page: what a source holds, what is chosen of it,
 * and the accept.
 */

import { useEffect, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Button,
  Card,
  EmptyState,
  FormField,
  Icon,
  Input,
  NativeSelect,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';
import { NewTabLink } from '@keelgate/components/links';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AcceptSkillDraftResponse, SkillDraft } from '@keelgate/shared/api';
import { useHasScope } from '../../../../_components/permissions-provider';
import { AddSkillsDialog } from '../../../_components/add-skills-dialog';
import { plural } from '../../../_components/skill-format';
import { StateLine } from '../../../_components/state-line';
import { checkSource, createDraft } from '../../../_services/sources-api';
import { SKILLS_WRITE_SCOPE } from '../../../_types';
import { draftQuery, githubUrl, shortCommit } from '../../../_types/sources';
import { keepNotice } from '../../../_utils/accept-notice';
import {
  chosenPlugins,
  chosenSkills,
  selectionProblem,
  withChoice,
  WHOLE,
  type Accepted,
  type Selection,
} from '../../../_utils/selection';
import { useDraft } from '../_hooks/use-draft';
import { ImportDialog, OUTSIDE_WARNING } from './import-dialog';
import { PluginRow } from './plugin-row';
import { UpdateView } from './update-view';

/** How the preview was started, kept in its address so that an expired one can start again. */
export interface DraftOrigin {
  address?: string;
  catalog?: string;
  integration?: string;
  /** The source whose update is previewed. */
  source?: string;
  upload?: boolean;
}

const UPDATE_WARNING =
  'Skills and plugins tell an agent what to do, and may hold programs it can run. Read the changes before you accept them.';

/** Plugins drawn at first and per "Show more"; a marketplace holds hundreds. */
const PAGE = 25;

const CATALOG_LABEL: Record<string, string> = {
  claude: 'Claude Code',
  codex: 'Codex',
  cursor: 'Cursor',
  copilot: 'Copilot',
};

function BackLink({ href, label }: { href: string; label: string }) {
  return (
    <Stack direction="horizontal">
      <Button variant="ghost" size="sm" asChild>
        <Link href={href}>
          <Icon name="arrow-left" size="xs" />
          {label}
        </Link>
      </Button>
    </Stack>
  );
}

export function DraftPage({ id, origin }: { id: string; origin: DraftOrigin }) {
  const { load, errors, want, retry, reload, expire } = useDraft(id);
  const back = origin.source
    ? { href: APP_ROUTES.catalogs.source(origin.source), label: 'Source' }
    : { href: APP_ROUTES.catalogs.root, label: 'Library' };

  return (
    <Stack gap="comfortable">
      <BackLink {...back} />
      {load.status === 'loading' ? (
        <Stack gap="comfortable" role="status" aria-label="Loading the preview">
          <Skeleton width="third" size="lg" />
          <Skeleton shape="block" size="xl" />
        </Stack>
      ) : load.status === 'expired' ? (
        <Expired origin={origin} />
      ) : load.status === 'error' ? (
        <Alert variant="error">
          <Stack gap="snug" align="start">
            <Text size="supporting">{load.error.message}</Text>
            <Button variant="outline" size="sm" onClick={() => void reload()}>
              Try again
            </Button>
          </Stack>
        </Alert>
      ) : (
        <Preview
          draft={load.draft}
          origin={origin}
          errors={errors}
          want={want}
          retry={retry}
          onExpired={expire}
        />
      )}
    </Stack>
  );
}

/** A preview lives an hour. Starting again reads the same place. */
function Expired({ origin }: { origin: DraftOrigin }) {
  const router = useRouter();
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);

  async function again() {
    const { source, address, catalog, integration } = origin;
    if (!source && !address) {
      setAdding(true);
      return;
    }
    setStarting(true);
    setError(null);
    if (source) {
      const res = await checkSource(source);
      if (res.error) setError(res.error.message);
      else if (res.data.draft) {
        router.replace(
          APP_ROUTES.catalogs.draft(res.data.draft.id, new URLSearchParams({ source }).toString()),
        );
        return;
      } else router.push(APP_ROUTES.catalogs.source(source));
    } else {
      const request = { address: address!, catalog, integration };
      const res = await createDraft(request);
      if (res.error) setError(res.error.message);
      else {
        router.replace(APP_ROUTES.catalogs.draft(res.data.id, draftQuery(request)));
        return;
      }
    }
    setStarting(false);
  }

  return (
    <Stack gap="comfortable">
      <EmptyState
        icon="clock"
        title="This preview has expired"
        description="A preview is kept for one hour. Start it again to see what the source holds now."
        action={
          <Button size="sm" disabled={starting} onClick={() => void again()}>
            {starting ? 'Reading…' : 'Start again'}
          </Button>
        }
      />
      {error && (
        <Alert variant="error">
          <Text size="supporting">{error}</Text>
        </Alert>
      )}
      {adding && <AddSkillsDialog uploadOnly={!!origin.upload} onClose={() => setAdding(false)} />}
    </Stack>
  );
}

interface PreviewProps {
  draft: SkillDraft;
  origin: DraftOrigin;
  errors: Readonly<Record<string, string>>;
  want: (names: string[]) => void;
  retry: (name: string) => void;
  onExpired: () => void;
}

function Preview({ draft, origin, errors, want, retry, onExpired }: PreviewProps) {
  const router = useRouter();
  const canWrite = useHasScope(SKILLS_WRITE_SCOPE);
  const only = draft.plugins.length === 1;
  const first = draft.plugins[0];
  // With one thing to take, it is taken and open from the start.
  const [selection, setSelection] = useState<Selection>(() =>
    only && first && !first.reason ? { [first.name]: WHOLE } : {},
  );
  const [open, setOpen] = useState<ReadonlySet<string>>(
    () => new Set(only && first ? [first.name] : []),
  );
  /** Programs ticked "Accept now", by plugin. */
  const [accepted, setAccepted] = useState<Accepted>({});
  const [search, setSearch] = useState('');
  const [limit, setLimit] = useState(PAGE);
  const [importing, setImporting] = useState(false);
  const [switching, setSwitching] = useState(false);
  const [catalogError, setCatalogError] = useState<string | null>(null);

  useEffect(() => {
    want([...new Set([...Object.keys(selection), ...open])]);
  }, [selection, open, want]);

  const onAccepted = (result: AcceptSkillDraftResponse) => {
    keepNotice(result.source.slug, { ...result, update: draft.update });
    router.push(APP_ROUTES.catalogs.source(result.source.slug));
  };

  async function choose(catalog: string) {
    const request = { address: origin.address!, catalog, integration: origin.integration };
    setSwitching(true);
    setCatalogError(null);
    const res = await createDraft(request);
    if (res.error) {
      setSwitching(false);
      setCatalogError(res.error.message);
      return;
    }
    router.replace(APP_ROUTES.catalogs.draft(res.data.id, draftQuery(request)));
  }

  const { source } = draft;
  const expires = new Date(draft.expiresAt).toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
  });
  const header = (
    <PageHeader
      title={draft.update ? `Update of ${source.name}` : source.name}
      description={
        draft.update
          ? 'Nothing changes until you accept it.'
          : 'Choose what to add. Nothing is saved until then.'
      }
      facts={[
        ...(source.repository
          ? [
              {
                label: 'Repository',
                icon: 'github' as const,
                value: source.ref ? `${source.repository} at ${source.ref}` : source.repository,
              },
            ]
          : []),
        ...(source.commit
          ? [{ label: 'Commit', value: shortCommit(source.commit), mono: true }]
          : []),
        { label: 'Preview kept until', icon: 'clock' as const, value: `Kept until ${expires}` },
      ]}
      {...(source.repository && {
        actions: (
          <Button asChild variant="outline" size="sm">
            <NewTabLink href={githubUrl(draft.githubWebUrl, source.repository, source.commit)}>
              <Icon name="external-link" size="xs" label="" />
              View on GitHub
            </NewTabLink>
          </Button>
        ),
      })}
    />
  );
  const outside = source.origin === 'external' && draft.kind !== 'upload' && (
    <StateLine status="degraded">
      This source is outside your organization. {draft.update ? UPDATE_WARNING : OUTSIDE_WARNING}
    </StateLine>
  );
  if (draft.update) {
    return (
      <>
        {header}
        {outside}
        <UpdateView
          draft={draft}
          errors={errors}
          retry={retry}
          canWrite={canWrite}
          onAccepted={onAccepted}
          onExpired={onExpired}
        />
      </>
    );
  }

  const text = search.trim().toLowerCase();
  const matching = text
    ? draft.plugins.filter(
        (p) =>
          `${p.name} ${p.description}`.toLowerCase().includes(text) ||
          p.skills.some((s) => `${s.name} ${s.description}`.toLowerCase().includes(text)),
      )
    : draft.plugins;
  const shown = matching.slice(0, limit);
  const chosen = draft.plugins.filter((p) => selection[p.name]);
  const programCount = chosenPlugins(draft, selection, accepted).reduce(
    (sum, p) => sum + (p.programs?.length ?? 0),
    0,
  );
  const whole = chosen.filter((p) => p.plugin && p.components?.length && selection[p.name]?.whole);
  const skills = chosenSkills(draft, selection).length;
  const unread = chosen.filter((p) => !p.read);
  const failed = unread.filter((p) => errors[p.name]);
  const problem = selectionProblem(draft, selection);
  const progress =
    unread.length === 0
      ? null
      : failed.length > 0
        ? `${plural(failed.length, 'plugin')} could not be read.`
        : `Reading plugins, ${chosen.length - unread.length} of ${chosen.length} done…`;

  return (
    <>
      {header}
      {outside}
      {draft.catalogs.length > 1 && origin.address && (
        <Stack maxWidth="card">
          <FormField label="Catalog" hint="The repository lists its plugins more than once.">
            <NativeSelect
              value={draft.catalog}
              disabled={switching}
              onChange={(e) => void choose(e.target.value)}
            >
              {draft.catalogs.map((c) => (
                <option key={c.path} value={c.path}>
                  {CATALOG_LABEL[c.format] ?? c.path}, {plural(c.plugins, 'plugin')}
                </option>
              ))}
            </NativeSelect>
          </FormField>
        </Stack>
      )}
      {catalogError && (
        <Alert variant="error">
          <Text size="supporting">{catalogError}</Text>
        </Alert>
      )}
      {!only && (
        <Stack maxWidth="card">
          <Input
            placeholder="Search plugins…"
            aria-label="Search plugins"
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
              setLimit(PAGE);
            }}
            startAdornment={<Icon name="search" size="2xs" label="" />}
          />
        </Stack>
      )}
      {draft.plugins.length === 0 ? (
        <EmptyState
          icon="box"
          title="Nothing to import"
          description="The catalog of this repository lists no plugin."
        />
      ) : shown.length === 0 ? (
        <EmptyState
          icon="search"
          title="No plugins match your search"
          description="Try a broader search, or clear the search."
          action={
            <Button variant="outline" size="sm" onClick={() => setSearch('')}>
              Clear search
            </Button>
          }
        />
      ) : (
        <Stack
          gap="none"
          align="stretch"
          style={{ borderBottom: '1px solid var(--color-border-subtle)' }}
        >
          {shown.map((plugin) => (
            <PluginRow
              key={plugin.name}
              draftId={draft.id}
              githubWebUrl={draft.githubWebUrl}
              plugin={plugin}
              repository={source.repository}
              choice={selection[plugin.name]}
              onChoice={(choice) => setSelection((s) => withChoice(s, plugin.name, choice))}
              open={open.has(plugin.name)}
              onOpen={(next) =>
                setOpen((prev) => {
                  const set = new Set(prev);
                  if (next) set.add(plugin.name);
                  else set.delete(plugin.name);
                  return set;
                })
              }
              error={errors[plugin.name]}
              onRetry={() => retry(plugin.name)}
              showStatus={source.exists || draft.kind === 'upload'}
              only={only}
              programs={{
                accepted: accepted[plugin.name] ?? [],
                onAccept: (id, on) =>
                  setAccepted((prev) => {
                    const rest = (prev[plugin.name] ?? []).filter((x) => x !== id);
                    return { ...prev, [plugin.name]: on ? [...rest, id] : rest };
                  }),
                ...(!canWrite && { refused: 'Accepting needs the skills:write permission.' }),
              }}
            />
          ))}
        </Stack>
      )}
      {matching.length > shown.length && (
        <Stack direction="horizontal">
          <Button variant="outline" size="sm" onClick={() => setLimit((n) => n + PAGE)}>
            Show more, {matching.length - shown.length} left
          </Button>
        </Stack>
      )}

      {/* Stays in reach however long the list is. */}
      <Stack style={{ position: 'sticky', bottom: 12, zIndex: 10 }}>
        <Card>
          <Stack
            direction="horizontal"
            align="center"
            justify="between"
            gap="cozy"
            paddingInline="comfortable"
            paddingBlock="cozy"
          >
            <Stack gap="snug" minWidth="none" role="status">
              <Text size="supporting">
                {chosen.length === 0
                  ? 'Nothing chosen'
                  : [
                      ...(only && !whole.length ? [] : [plural(chosen.length, 'plugin')]),
                      `${plural(skills, 'skill')} chosen`,
                      ...(programCount ? [`accepting ${plural(programCount, 'program')}`] : []),
                    ].join(', ')}
              </Text>
              {chosen.length > 0 && (progress || problem) && (
                <Text size="caption" color="muted">
                  {progress ?? problem}
                </Text>
              )}
              {!canWrite && (
                <Text size="caption" color="muted">
                  Importing needs the skills:write permission.
                </Text>
              )}
            </Stack>
            <Stack direction="horizontal" align="center" justify="end" gap="snug" shrink={false}>
              {failed.length > 0 && (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => failed.forEach((p) => retry(p.name))}
                >
                  Try again
                </Button>
              )}
              {!only && chosen.length > 0 && (
                <Button variant="ghost" size="sm" onClick={() => setSelection({})}>
                  Clear
                </Button>
              )}
              <Button
                size="sm"
                disabled={!!problem || !canWrite}
                onClick={() => setImporting(true)}
              >
                {draft.kind === 'upload' ? 'Upload' : 'Import'}
              </Button>
            </Stack>
          </Stack>
        </Card>
      </Stack>

      {importing && (
        <ImportDialog
          draft={draft}
          selection={selection}
          accepted={accepted}
          onClose={() => setImporting(false)}
          onAccepted={onAccepted}
          onExpired={onExpired}
        />
      )}
    </>
  );
}
