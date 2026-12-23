'use client';

/** @tier 3 — skills/[marketplace]/[...path]-scoped. The skill page: the header, what the skill is for and who gets
 * it, then its tabs, with a column of cards beside SKILL.md. */

import { useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Button,
  Card,
  CardContent,
  CardHeader,
  CodeBlock,
  CopyButton,
  Icon,
  SegmentedControl,
  Show,
  Skeleton,
  Stack,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Text,
} from '@keelgate/hades';
import {
  ClampedMarkdownCard,
  InstructionsMarkdown,
  RawMarkdown,
  useIsWide,
} from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { BundleSkill, Marketplace, Skill } from '@keelgate/shared/api';
import { useHasScope } from '../../../../../_components/permissions-provider';
import { BundleWizard } from '../../../../_components/bundle-wizard';
import { LoadErrorAlert } from '../../../../_components/load-error-alert';
import { formatBytes, plural } from '../../../../_components/skill-format';
import { SKILL_MD, useSkillFiles } from '../../../../_hooks/use-skill-files';
import { BUNDLES_WRITE_SCOPE, type BundleRow, type SkillsLoadError } from '../../../../_types';
import { skillUsage } from '../../../../_services/skills-api';
import { SkillUsage } from './skill-usage';
import { useSkillBundles } from '../_hooks/use-skill-bundles';
import { AddToBundle } from './add-to-bundle';
import { SkillBundlesCard } from './skill-bundles-card';
import { SkillDetailsCard, SkillToolsCard } from './skill-details-card';
import { SkillFilesCard } from './skill-files-card';
import { SkillHeader, type StoredSource } from './skill-header';

type MarkdownView = 'rendered' | 'raw';

/** The SKILL.md body without the frontmatter and first heading the header already shows. */
function bodyWithoutTitle(content: string): string {
  const frontmatter = /^---\r?\n[\s\S]*?\r?\n---\r?\n?/.exec(content);
  const body = frontmatter ? content.slice(frontmatter[0].length).trimStart() : content;
  return body.replace(/^# .+\r?\n/, '').trimStart();
}

/** "1.8 KB, 55 lines". */
const sizeLine = (bytes: number, text: string) =>
  `${formatBytes(bytes)}, ${text.replace(/\n$/, '').split('\n').length} lines`;

interface SkillDetailProps {
  skill: Skill;
  /** Undefined when the Marketplace list could not be read; the Synced row then goes. */
  marketplace?: Marketplace;
  /** Every Marketplace, for the New bundle wizard's catalog. */
  marketplaces: Marketplace[];
  bundles: BundleRow[];
  /** Why the bundles could not be loaded. */
  bundlesError?: string;
  /** Set for a skill that was imported or uploaded. */
  stored?: StoredSource;
}

/**
 * "In 2 bundles". The number of agents is said only for one bundle: an agent may hold two, and the
 * counts of several would count it twice.
 */
function reachLine(bundles: BundleRow[]): string {
  if (bundles.length === 0) return 'In no bundle, so no agent gets it yet.';
  const line = `In ${plural(bundles.length, 'bundle')}`;
  const agents = bundles.length === 1 ? bundles[0]!.agentCount : null;
  if (agents === null) return `${line}.`;
  return agents === 0
    ? `${line}, used by no agent.`
    : `${line}, used by ${plural(agents, 'agent')}.`;
}

/** The skill as a bundle holds it. */
function asBundleSkill(skill: Skill): BundleSkill {
  const { marketplace, path, repository, ref, commit } = skill;
  return { marketplace, path, repository, ref, commit, skill };
}

export function SkillDetail({
  skill,
  marketplace,
  marketplaces,
  bundles,
  bundlesError,
  stored,
}: SkillDetailProps) {
  const router = useRouter();
  const { files, selected, content, failure, open } = useSkillFiles(skill);
  const loadUsage = useMemo(
    () => skillUsage(skill.marketplace, skill.path),
    [skill.marketplace, skill.path],
  );
  const bundled = useMemo(() => asBundleSkill(skill), [skill]);
  const { holding, candidates, add, pending, error } = useSkillBundles(bundled, bundles);
  const canWrite = useHasScope(BUNDLES_WRITE_SCOPE) && !bundlesError;
  const [creating, setCreating] = useState(false);
  const filesCard = <SkillFilesCard files={files} selectedPath={selected.path} onSelect={open} />;

  // "Internal" says something only where third-party skills are listed beside this one.
  const internal = skill.origin === 'internal' && marketplaces.some((m) => m.origin !== 'internal');

  return (
    <Stack gap="comfortable">
      <SkillHeader
        {...(stored && { stored })}
        skill={skill}
        internal={internal}
        {...(canWrite && {
          addTo: (
            <AddToBundle
              candidates={candidates}
              onAdd={(b) => void add(b)}
              onNew={() => setCreating(true)}
              disabled={pending}
            />
          ),
        })}
      />
      {error && (
        <Alert variant="error">
          <Text size="caption" color="status-error">
            {error}
          </Text>
        </Alert>
      )}
      <Stack gap="snug" style={{ maxWidth: '72ch' }}>
        <Text
          size="supporting"
          color={skill.description ? 'foreground' : 'subtle'}
          style={{ overflowWrap: 'anywhere' }}
        >
          {skill.description || 'No description in SKILL.md.'}
        </Text>
        {!bundlesError && (
          <Text size="supporting" color="muted">
            {reachLine(holding)}
          </Text>
        )}
      </Stack>

      <Tabs defaultValue="overview">
        <TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="files">Files</TabsTrigger>
          <TabsTrigger value="usage">Usage</TabsTrigger>
        </TabsList>
        <TabsContent value="usage">
          <SkillUsage key={skill.marketplace + '/' + skill.path} load={loadUsage} />
        </TabsContent>

        <TabsContent value="overview">
          {/* The agent overview's columns: full width stacked, side by side from xl. */}
          <Stack direction={{ base: 'vertical', xl: 'horizontal' }} gap="comfortable">
            <Stack gap="comfortable" grow minWidth="none">
              <ClampedMarkdownCard
                title={SKILL_MD}
                description={sizeLine(
                  new TextEncoder().encode(skill.content).length,
                  skill.content,
                )}
                content={skill.content}
                rendered={bodyWithoutTitle(skill.content)}
                label={SKILL_MD}
                fill
              />
            </Stack>
            <Stack
              gap="comfortable"
              minWidth={{ base: 'none', xl: 'detail-panel' }}
              maxWidth={{ base: 'full', xl: 'detail-panel' }}
              shrink={false}
            >
              <SkillBundlesCard bundles={holding} error={bundlesError} />
              <SkillToolsCard tools={skill.tools} />
              <SkillDetailsCard skill={skill} marketplace={marketplace} stored={!!stored} />
            </Stack>
          </Stack>
        </TabsContent>

        <TabsContent value="files">
          {/* Below xl the tree sits above the open file. */}
          <Stack gap="comfortable">
            <Show below="xl">{filesCard}</Show>
            <Stack direction="horizontal" align="start" gap="comfortable">
              <Stack grow minWidth="none">
                <OpenFile
                  path={selected.path}
                  size={selected.size}
                  content={content}
                  failure={failure}
                  onRetry={() => open(selected.path)}
                  onBack={() => open(SKILL_MD)}
                />
              </Stack>
              <Show above="xl">
                <Stack gap="comfortable" minWidth="detail-panel" maxWidth="detail-panel">
                  {filesCard}
                </Stack>
              </Show>
            </Stack>
          </Stack>
        </TabsContent>
      </Tabs>

      {creating && (
        <BundleWizard
          marketplaces={marketplaces}
          initialSkills={[bundled]}
          onClose={() => setCreating(false)}
          onSaved={(b) => router.push(APP_ROUTES.catalogs.bundle(b.slug))}
        />
      )}
    </Stack>
  );
}

interface OpenFileProps {
  path: string;
  size: number;
  /** Undefined while the file loads or after it failed. */
  content: string | undefined;
  failure: SkillsLoadError | undefined;
  onRetry: () => void;
  onBack: () => void;
}

/** SKILL.md, or the file picked in the tree. Markdown gets Rendered and Raw; any other file is plain text. */
function OpenFile({ path, size, content, failure, onRetry, onBack }: OpenFileProps) {
  const [view, setView] = useState<MarkdownView>('rendered');
  const isSkillMd = path === SKILL_MD;
  const isMarkdown = path.toLowerCase().endsWith('.md');
  const wide = useIsWide();

  const actions = (
    <Stack direction="horizontal" align="center" gap="snug" wrap>
      {isMarkdown && content !== undefined && (
        <SegmentedControl
          aria-label="File view"
          value={view}
          onChange={(value) => setView(value === 'raw' ? 'raw' : 'rendered')}
          options={[
            { value: 'rendered', label: 'Rendered' },
            { value: 'raw', label: 'Raw' },
          ]}
        />
      )}
      {isMarkdown && content !== undefined && <CopyButton value={content} label={`Copy ${path}`} />}
      {!isSkillMd && (
        <Button variant="ghost" size="sm" onClick={onBack}>
          <Icon name="arrow-left" size="xs" />
          SKILL.md
        </Button>
      )}
    </Stack>
  );

  return (
    <Card>
      <CardHeader
        compact
        leadingIcon={isMarkdown ? 'file' : 'file-code'}
        title={path}
        description={content === undefined ? formatBytes(size) : sizeLine(size, content)}
        divider
        action={wide ? actions : undefined}
      />
      <CardContent padded>
        {/* A phone has no room beside the path for the file's controls, so they lead the body. */}
        {!wide && (
          <Stack paddingBottom="cozy" minWidth="none">
            {actions}
          </Stack>
        )}
        {failure ? (
          <LoadErrorAlert error={failure} onRetry={onRetry} />
        ) : content === undefined ? (
          <Stack role="status" aria-label="Loading the file" gap="snug">
            <Skeleton shape="line" width="full" />
            <Skeleton shape="line" width="full" />
            <Skeleton shape="block" width="full" size="xl" />
          </Stack>
        ) : isMarkdown && view === 'rendered' ? (
          <InstructionsMarkdown content={isSkillMd ? bodyWithoutTitle(content) : content} />
        ) : isMarkdown ? (
          <RawMarkdown content={content} />
        ) : (
          <CodeBlock key={path} text={content} />
        )}
      </CardContent>
    </Card>
  );
}
