'use client';

/**
 * @tier 3 — skills/sources-scoped. One source: its version, its skills and bundles, updates, and
 * what can be changed about it. A source declared in files is read-only.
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
import type { SkillSourceDetail, StoredSkill } from '@keelgate/shared/api';
import { useHasScope, useTenantLocked } from '../../../../_components/permissions-provider';
import { AddSkillsDialog } from '../../../_components/add-skills-dialog';
import { LoadErrorAlert } from '../../../_components/load-error-alert';
import { clampLines } from '../../../_components/skill-chips';
import { plural } from '../../../_components/skill-format';
import {
  checkSource,
  deleteSource,
  deleteUploadedSkill,
  fetchSource,
} from '../../../_services/sources-api';
import { SKILLS_WRITE_SCOPE, skillHref, toBrowse, type SkillsLoadError } from '../../../_types';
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
  /** 'source', or the uploaded skill to remove. */
  const [removing, setRemoving] = useState<'source' | StoredSkill | null>(null);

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

  const holders = (path?: string) =>
    source.bundles.filter((b) => (path ? b.skills.includes(path) : b.skills.length > 0));
  const checkError = checkFailure ?? source.checkError;

  return (
    <>
      <PageHeader
        title={source.name}
        {...((source.updateAvailable || source.declared) && {
          status: (
            <Badge variant="secondary" size="sm">
              {source.declared ? 'Managed in files' : 'Update available'}
            </Badge>
          ),
        })}
        description={
          upload
            ? 'Skills that were uploaded as files.'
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
              <Link
                href={`${APP_ROUTES.catalogs.root}?marketplace=${encodeURIComponent(source.slug)}`}
              >
                catalog
              </Link>
            </Anchor>
            .
          </Text>
        </Alert>
      ) : (
        <Stack direction={{ base: 'vertical', xl: 'horizontal' }} gap="relaxed">
          <Stack grow minWidth="none" gap="relaxed">
            <Card column divide>
              <CardHeader compact title={`Skills (${source.skills.length})`} />
              {source.skills.map((skill) => (
                <SkillRow
                  key={skill.path}
                  slug={source.slug}
                  skill={skill}
                  download={upload}
                  {...(upload && canWrite && { onRemove: () => setRemoving(skill) })}
                />
              ))}
            </Card>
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
          name={removing === 'source' ? source.name : removing.title || removing.name}
          holders={holders(removing === 'source' ? undefined : removing.path)}
          remove={() =>
            removing === 'source' ? deleteSource(source.slug) : deleteUploadedSkill(removing.path)
          }
          onClose={() => setRemoving(null)}
          onRemoved={() => {
            setRemoving(null);
            // The last uploaded skill takes the uploads source with it.
            if (removing === 'source' || source.skills.length === 1) {
              router.push(APP_ROUTES.catalogs.sources);
            } else void reload();
          }}
        />
      )}
    </>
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
                <Link href={skillHref({ marketplace: slug, path: skill.path }, toBrowse({}))}>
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
              <a
                href={ApiRoute.skillSources.archive(slug, skill.path)}
                download
                aria-label={`Download ${title}`}
              >
                <Icon name="arrow-down" size="xs" label="" />
                Download
              </a>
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
            No bundle holds a skill of this source, so no agent gets one.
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
                plural(bundle.skills.length, 'skill'),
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
