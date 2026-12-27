'use client';

/**
 * @tier 3 — catalogs/sources-scoped. One source: its version, its plugins, skills and bundles,
 * updates, and what can be changed about it. A source declared in files is read-only.
 */

import { useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Anchor,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Stack,
  Text,
} from '@keelgate/hades';
import { PageHeader, TimeAgo, type PageFact } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { SkillSourceDetail, SkillSourcePlugin, StoredSkill } from '@keelgate/shared/api';
import { useHasScope, useTenantLocked } from '../../../../_components/permissions-provider';
import { AddSkillsDialog } from '../../../_components/add-skills-dialog';
import { LoadErrorAlert } from '../../../_components/load-error-alert';
import { clampLines } from '../../../_components/skill-chips';
import { plural } from '../../../_components/skill-format';
import { holdsLine, pluginStates } from '../../../_components/plugin-words';
import { StateLine } from '../../../_components/state-line';
import {
  checkSource,
  deleteSource,
  deleteUploadedPlugin,
  deleteUploadedSkill,
  fetchSource,
} from '../../../_services/sources-api';
import {
  SKILLS_WRITE_SCOPE,
  WHOLE_LIBRARY,
  libraryHref,
  skillHref,
  type SkillsLoadError,
} from '../../../_types';
import { githubUrl, KIND_LABEL, partLine, shortCommit } from '../../../_types/sources';
import { dropNotice, noticeFor, type AcceptNotice } from '../../../_utils/accept-notice';
import { EditSourceDialog } from './edit-source-dialog';
import { RemoveDialog } from './remove-dialog';

interface Props {
  initialSource: SkillSourceDetail | null;
  initialError: SkillsLoadError | null;
}

function Imported({ notice }: { notice: AcceptNotice }) {
  return (
    <Alert variant="info" role="status">
      <Stack gap="snug">
        <Text size="supporting">
          {notice.update ? 'The update is accepted.' : 'Added.'}
          {notice.bundles.length > 0 && ' New bundles: '}
          {notice.bundles.map((bundle, i) => (
            <Text as="span" size="supporting" key={bundle.slug}>
              {i > 0 && ', '}
              <Anchor asChild>
                <Link href={APP_ROUTES.catalogs.bundle(bundle.slug)}>{bundle.slug}</Link>
              </Anchor>{' '}
              ({plural(bundle.skills, 'skill')})
            </Text>
          ))}
          {notice.bundles.length > 0 &&
            '. Assign a bundle on an agent’s page, under Skills and plugins.'}
        </Text>
        {notice.warnings.map((warning) => (
          <Text key={warning} size="caption" color="status-degraded">
            {warning}
          </Text>
        ))}
      </Stack>
    </Alert>
  );
}

export function SourcePage({ initialSource, initialError }: Props) {
  const [source, setSource] = useState(initialSource);
  const [error, setError] = useState(initialError);
  const slug = initialSource?.slug;
  const [notice] = useState(() => (slug ? noticeFor(slug) : null));
  useEffect(() => dropNotice, []);

  const reload = useCallback(async () => {
    if (!slug) return window.location.reload();
    const res = await fetchSource(slug);
    if (res.error) setError(res.error);
    else {
      setSource(res.data);
      setError(null);
    }
  }, [slug]);

  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal">
        <Button variant="ghost" size="sm" asChild>
          <Link href={APP_ROUTES.catalogs.sources}>
            <Icon name="arrow-left" size="xs" />
            Sources
          </Link>
        </Button>
      </Stack>
      {notice && <Imported notice={notice} />}
      {error && <LoadErrorAlert error={error} onRetry={() => void reload()} />}
      {source && <Source source={source} onChange={setSource} reload={reload} />}
    </Stack>
  );
}

interface SourceProps {
  source: SkillSourceDetail;
  onChange: (source: SkillSourceDetail) => void;
  reload: () => Promise<void>;
}

function facts(source: SkillSourceDetail): PageFact[] {
  const { repository, ref, commit, createdBy, updatedBy, updatedAt } = source;
  return [
    { label: 'Kind', value: KIND_LABEL[source.kind] },
    ...(repository
      ? [
          {
            label: 'Repository',
            icon: 'github' as const,
            value: (
              <Anchor
                href={githubUrl(source.githubWebUrl, repository)}
                target="_blank"
                rel="noopener noreferrer"
              >
                {source.folder ? `${repository}/${source.folder}` : repository}
              </Anchor>
            ),
          },
        ]
      : []),
    ...(ref ? [{ label: 'Branch or tag', icon: 'git-branch' as const, value: ref }] : []),
    ...(commit ? [{ label: 'Version', value: shortCommit(commit), mono: true }] : []),
    ...(updatedAt
      ? [
          {
            label: 'Last change',
            icon: 'clock' as const,
            value: (
              <>
                Changed by {updatedBy?.name || createdBy?.name} <TimeAgo at={updatedAt} />
              </>
            ),
          },
        ]
      : []),
  ];
}

function Source({ source, onChange, reload }: SourceProps) {
  const router = useRouter();
  const mayWrite = useHasScope(SKILLS_WRITE_SCOPE);
  const locked = useTenantLocked();
  const canWrite = mayWrite && !locked && !source.declared;
  const upload = source.kind === 'upload';
  const [checking, setChecking] = useState(false);
  const [checked, setChecked] = useState<string | null>(null);
  const [checkFailure, setCheckFailure] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  const [adding, setAdding] = useState(false);
  /** 'source', or the uploaded skill or plugin to remove. */
  const [removing, setRemoving] = useState<Removing | null>(null);

  async function check() {
    setChecking(true);
    setChecked(null);
    setCheckFailure(null);
    const res = await checkSource(source.slug);
    if (res.error) {
      setChecking(false);
      setCheckFailure(res.error.message);
      return;
    }
    if (res.data.draft) {
      const query = new URLSearchParams({ source: source.slug }).toString();
      router.push(APP_ROUTES.catalogs.draft(res.data.draft.id, query));
      return;
    }
    setChecking(false);
    setChecked('No newer version.');
    await reload();
  }

  const plugins = source.plugins.filter((p) => p.plugin);
  const checkError = checkFailure ?? source.checkError;

  return (
    <>
      <PageHeader
        title={source.name}
        {...((source.updateAvailable || source.declared) && {
          status: (
            <StateLine status={source.declared ? 'muted' : 'pending'}>
              {source.declared ? 'Managed in files' : 'Update available'}
            </StateLine>
          ),
        })}
        description={
          upload
            ? 'Skills and plugins that were uploaded as files.'
            : source.follow
              ? 'New commits of its branch are accepted without a person.'
              : source.declared
                ? 'Declared in the configuration, where it is changed.'
                : 'Agents get the accepted version until someone accepts a newer one.'
        }
        facts={facts(source)}
        {...(canWrite &&
          (upload || source.updateAvailable) && {
            primaryAction: upload ? (
              <Button size="sm" onClick={() => setAdding(true)}>
                <Icon name="arrow-up" size="xs" label="" />
                Upload
              </Button>
            ) : (
              <Button size="sm" disabled={checking} onClick={() => void check()}>
                {checking ? 'Reading…' : 'Review update'}
              </Button>
            ),
          })}
        {...(canWrite && {
          actions: (
            <>
              {!upload && !source.updateAvailable && (
                <Button
                  variant="outline"
                  size="sm"
                  disabled={checking}
                  onClick={() => void check()}
                >
                  <Icon name="refresh-cw" size="xs" label="" />
                  {checking ? 'Checking…' : 'Check for updates'}
                </Button>
              )}
              <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
                <Icon name="edit" size="xs" label="" />
                Edit
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={`More actions for ${source.name}`}
                  >
                    <Icon name="more-horizontal" size="2xs" label="" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem onSelect={() => setRemoving('source')}>Remove</DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </>
          ),
        })}
      />
      <Stack role="status">
        {checked && (
          <Text size="supporting" color="muted">
            {checked}
          </Text>
        )}
      </Stack>
      {checkError && (
        <Alert variant="error">
          <Text size="supporting">The last check failed. {checkError}</Text>
        </Alert>
      )}
      {source.declared ? (
        <Alert variant="info">
          <Text size="supporting">
            Managed in files. Its skills are in the{' '}
            <Anchor asChild>
              <Link href={libraryHref({ ...WHOLE_LIBRARY, source: source.slug })}>library</Link>
            </Anchor>
            .
          </Text>
        </Alert>
      ) : (
        <Stack direction={{ base: 'vertical', xl: 'horizontal' }} gap="relaxed">
          <Stack grow minWidth="none" gap="relaxed">
            {plugins.length > 0 && (
              <Card column divide>
                <CardHeader compact title={`Plugins (${plugins.length})`} />
                {plugins.map((plugin) => (
                  <PluginRow
                    key={plugin.name}
                    slug={source.slug}
                    plugin={plugin}
                    {...(upload && canWrite && { onRemove: () => setRemoving({ plugin }) })}
                  />
                ))}
              </Card>
            )}
            {source.skills.length > 0 && (
              <Card column divide>
                <CardHeader compact title={`Skills (${source.skills.length})`} />
                {source.skills.map((skill) => (
                  <SkillRow
                    key={skill.path}
                    slug={source.slug}
                    skill={skill}
                    download={upload}
                    {...(upload && canWrite && { onRemove: () => setRemoving({ skill }) })}
                  />
                ))}
              </Card>
            )}
            <LeftOut source={source} />
          </Stack>
          <Stack
            minWidth={{ base: 'none', xl: 'detail-panel' }}
            maxWidth={{ base: 'full', xl: 'detail-panel' }}
          >
            <Bundles source={source} />
          </Stack>
        </Stack>
      )}
      {editing && (
        <EditSourceDialog
          source={source}
          onClose={() => setEditing(false)}
          onSaved={(saved) => {
            onChange(saved);
            setEditing(false);
          }}
          onStale={() => void reload()}
        />
      )}
      {adding && <AddSkillsDialog uploadOnly onClose={() => setAdding(false)} />}
      {removing && (
        <RemoveDialog
          {...removal(source, removing)}
          onClose={() => setRemoving(null)}
          onRemoved={() => {
            setRemoving(null);
            if (removing === 'source' || emptied(source, removing)) {
              router.push(APP_ROUTES.catalogs.sources);
            } else void reload();
          }}
        />
      )}
    </>
  );
}

type Removing = 'source' | { skill: StoredSkill } | { plugin: SkillSourcePlugin };

/**
 * The plugin that a removal takes. A skill of an uploaded plugin takes the plugin with it, as a
 * plugin is one item. Skills uploaded by themselves share a name that is no plugin.
 */
function pluginGone(source: SkillSourceDetail, removing: Exclude<Removing, 'source'>) {
  return 'plugin' in removing
    ? removing.plugin.name
    : removing.skill.plugins.find((name) =>
        source.plugins.some((p) => p.plugin && p.name === name),
      );
}

/** What the dialog names, which bundles stand in the way, and the request. */
function removal(source: SkillSourceDetail, removing: Removing) {
  if (removing === 'source') {
    return {
      name: source.name,
      holders: source.bundles.filter((b) => b.skills.length > 0 || !!b.plugins?.length),
      remove: () => deleteSource(source.slug),
    };
  }
  const plugin = pluginGone(source, removing);
  const paths =
    'skill' in removing && !plugin
      ? [removing.skill.path]
      : source.skills.filter((s) => s.plugins.includes(plugin!)).map((s) => s.path);
  const holders = source.bundles.filter(
    (b) => b.skills.some((s) => paths.includes(s)) || !!(plugin && b.plugins?.includes(plugin)),
  );
  if ('plugin' in removing) {
    const skills = paths.length ? `Its ${plural(paths.length, 'skill')} go with it.` : undefined;
    return {
      name: removing.plugin.title || removing.plugin.name,
      holders,
      ...(skills && { note: paths.length === 1 ? 'Its skill goes with it.' : skills }),
      remove: () => deleteUploadedPlugin(removing.plugin.name),
    };
  }
  return {
    name: removing.skill.title || removing.skill.name,
    holders,
    ...(plugin && { note: `It is part of the plugin ${plugin}, which is removed whole.` }),
    remove: () => deleteUploadedSkill(removing.skill.path),
  };
}

/** The last uploaded item takes the uploads source with it. */
function emptied(source: SkillSourceDetail, removing: Exclude<Removing, 'source'>): boolean {
  const gone = pluginGone(source, removing);
  const skills = source.skills.filter((s) =>
    'skill' in removing && s.path === removing.skill.path
      ? false
      : !(gone && s.plugins.includes(gone)),
  );
  return skills.length === 0 && !source.plugins.some((p) => p.plugin && p.name !== gone);
}

function PluginRow({
  slug,
  plugin,
  onRemove,
}: {
  slug: string;
  plugin: SkillSourcePlugin;
  onRemove?: () => void;
}) {
  const title = plugin.title || plugin.name;
  const moved = !!plugin.latestCommit && plugin.latestCommit !== plugin.commit;
  return (
    <Stack
      direction={{ base: 'vertical', md: 'horizontal' }}
      justify="between"
      gap="cozy"
      paddingInline="comfortable"
      paddingBlock="cozy"
      data-slot="source-plugin"
    >
      <Stack gap="tight" grow minWidth="none">
        <Stack direction="horizontal" align="baseline" gap="snug" wrap>
          <Text as="span" size="supporting" weight="emphasis">
            {/* A plugin of which single skills were taken has no page of its own. */}
            {plugin.whole ? (
              <Anchor asChild>
                <Link href={APP_ROUTES.catalogs.plugin(slug, plugin.name)}>{title}</Link>
              </Anchor>
            ) : (
              title
            )}
          </Text>
          {plugin.version && (
            <Text as="span" size="caption" color="subtle" tabular>
              version {plugin.version}
            </Text>
          )}
        </Stack>
        <Text size="caption" color="muted">
          {plugin.whole ? holdsLine(plugin.counts) : 'Only single skills of it are imported.'}
        </Text>
        {pluginStates({ programs: plugin.programs, updateAvailable: moved }).map((state) => (
          <StateLine key={state.words} status={state.status}>
            {state.words}
          </StateLine>
        ))}
      </Stack>
      {onRemove && (
        <Stack direction="horizontal" align="center" shrink={false}>
          <Button variant="ghost" size="sm" aria-label={`Remove ${title}`} onClick={onRemove}>
            <Icon name="trash" size="xs" label="" />
            Remove
          </Button>
        </Stack>
      )}
    </Stack>
  );
}

function SkillRow({
  slug,
  skill,
  download,
  onRemove,
}: {
  slug: string;
  skill: StoredSkill;
  download: boolean;
  onRemove?: () => void;
}) {
  const title = skill.title || skill.name;
  return (
    <Stack
      direction={{ base: 'vertical', md: 'horizontal' }}
      justify="between"
      gap="cozy"
      paddingInline="comfortable"
      paddingBlock="cozy"
      data-slot="source-skill"
    >
      <Stack gap="tight" grow minWidth="none">
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <Text as="span" size="supporting" weight="emphasis">
            {skill.removed ? (
              title
            ) : (
              <Anchor asChild>
                <Link href={skillHref({ marketplace: slug, path: skill.path }, WHOLE_LIBRARY)}>
                  {title}
                </Link>
              </Anchor>
            )}
          </Text>
          {skill.removed && (
            <Badge variant="secondary" size="sm">
              Removed, kept for a bundle
            </Badge>
          )}
        </Stack>
        {skill.description && (
          <Text size="caption" color="muted" title={skill.description} style={clampLines(2)}>
            {skill.description}
          </Text>
        )}
        <Text size="caption" color="subtle">
          Accepted by {skill.updatedBy.name} <TimeAgo at={skill.updatedAt} />
        </Text>
      </Stack>
      {(download || onRemove) && (
        <Stack direction="horizontal" align="center" gap="tight" shrink={false}>
          {download && (
            <Button asChild variant="ghost" size="sm">
              <Link
                href={ApiRoute.skillSources.archive(slug, skill.path)}
                download
                aria-label={`Download ${title}`}
              >
                <Icon name="arrow-down" size="xs" label="" />
                Download
              </Link>
            </Button>
          )}
          {onRemove && (
            <Button variant="ghost" size="sm" aria-label={`Remove ${title}`} onClick={onRemove}>
              <Icon name="trash" size="xs" label="" />
              Remove
            </Button>
          )}
        </Stack>
      )}
    </Stack>
  );
}

function LeftOut({ source }: { source: SkillSourceDetail }) {
  const plugins = source.plugins.filter((p) => p.leftOut.length > 0);
  if (plugins.length === 0) return null;
  return (
    <Card column divide>
      <CardHeader compact title="Not imported" />
      {plugins.map((plugin) => (
        <Stack key={plugin.name} gap="tight" paddingInline="comfortable" paddingBlock="cozy">
          <Text size="supporting">{plugin.name}</Text>
          <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
            {plugin.leftOut.map(partLine).join('; ')}
          </Text>
        </Stack>
      ))}
    </Card>
  );
}

function Bundles({ source }: { source: SkillSourceDetail }) {
  return (
    <Card column divide>
      <CardHeader compact title={`Bundles (${source.bundles.length})`} />
      {source.bundles.length === 0 ? (
        <CardContent padded>
          <Text size="supporting" color="muted">
            No bundle holds anything of this source, so no agent gets it.
          </Text>
        </CardContent>
      ) : (
        source.bundles.map((bundle) => (
          <Stack key={bundle.slug} gap="tight" paddingInline="comfortable" paddingBlock="cozy">
            <Text size="supporting">
              <Anchor asChild>
                <Link href={APP_ROUTES.catalogs.bundle(bundle.slug)}>{bundle.name}</Link>
              </Anchor>
            </Text>
            <Text size="caption" color="muted">
              {[
                ...(bundle.plugins?.length
                  ? [`holds ${bundle.plugins.join(', ')}`]
                  : [plural(bundle.skills.length, 'skill')]),
                ...(bundle.plugin ? [`from the plugin ${bundle.plugin}`] : []),
                ...(bundle.edited ? ['edited here'] : []),
              ].join(', ')}
            </Text>
          </Stack>
        ))
      )}
    </Card>
  );
}
