'use client';

/**
 * @tier 3 — skills/[marketplace]/[...path]-scoped. The skill page: the header, what the skill is for
 * and who gets it, then its files with what SKILL.md sets and names, and its usage.
 */

import { useCallback, useMemo, useRef, useState } from 'react';
import { useRouter } from 'next/navigation';
import { Alert, Stack, Tabs, TabsContent, TabsList, TabsTrigger, Text } from '@keelgate/hades';
import { useMinWidth } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { BundleSkill, Marketplace, Skill, SkillReference } from '@keelgate/shared/api';
import { useHasScope } from '../../../../../_components/permissions-provider';
import { BundleWizard } from '../../../../_components/bundle-wizard';
import { FileBrowser, useSelectedFile } from '../../../../_components/file-browser/file-browser';
import { plural } from '../../../../_components/skill-format';
import { BUNDLES_WRITE_SCOPE, type BundleRow } from '../../../../_types';
import { fetchSkillFile, skillUsage } from '../../../../_services/skills-api';
import { SkillUsage } from './skill-usage';
import { useSkillBundles } from '../_hooks/use-skill-bundles';
import { AddToBundle } from './add-to-bundle';
import { SkillBundlesCard } from './skill-bundles-card';
import { SkillDetailsCard, SkillToolsCard } from './skill-details-card';
import { SkillFrontmatterCard, SkillOmittedCard, SkillReferencesCard } from './skill-facts';
import { SkillHeader, type StoredSource } from './skill-header';

const SKILL_MD = 'SKILL.md';
/** From this width the facts fit beside the files without squeezing the code. */
const FACTS_BESIDE = 1680;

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
  const { path: file, line, select } = useSelectedFile();
  const [tab, setTab] = useState('files');
  const browser = useRef<HTMLDivElement>(null);
  const beside = useMinWidth(FACTS_BESIDE);
  const size = useMemo(() => new TextEncoder().encode(skill.content).length, [skill.content]);
  const files = useMemo(
    () => [{ path: SKILL_MD, size, type: 'text' as const }, ...skill.files],
    [skill.files, size],
  );
  const initial = useMemo(
    () => ({ [SKILL_MD]: { path: SKILL_MD, size, type: 'text' as const, content: skill.content } }),
    [skill.content, size],
  );
  const loadFile = useCallback(
    (path: string, signal: AbortSignal) =>
      fetchSkillFile({ marketplace: skill.marketplace, path: skill.path, file: path }, signal),
    [skill.marketplace, skill.path],
  );
  const loadUsage = useMemo(
    () => skillUsage(skill.marketplace, skill.path),
    [skill.marketplace, skill.path],
  );
  const bundled = useMemo(() => asBundleSkill(skill), [skill]);
  const { holding, candidates, add, pending, error } = useSkillBundles(bundled, bundles);
  const canWrite = useHasScope(BUNDLES_WRITE_SCOPE) && !bundlesError;
  const [creating, setCreating] = useState(false);

  /** Opens the line that names a file, wherever on the page that was asked from. */
  function show(reference: SkillReference) {
    select(reference.from, reference.line);
    browser.current?.scrollIntoView?.({ block: 'start', behavior: 'smooth' });
  }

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

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="files">Files</TabsTrigger>
          <TabsTrigger value="usage">Usage</TabsTrigger>
        </TabsList>
        <TabsContent value="usage">
          <SkillUsage key={skill.marketplace + '/' + skill.path} load={loadUsage} />
        </TabsContent>

        <TabsContent value="files">
          <Stack direction={beside ? 'horizontal' : 'vertical'} align="stretch" gap="comfortable">
            <Stack ref={browser} grow={beside} minWidth="none" align="stretch">
              <FileBrowser
                key={skill.marketplace + '/' + skill.path}
                label={`Files of ${skill.title}`}
                files={files}
                initial={initial}
                loadFile={loadFile}
                selected={file}
                line={line}
                onSelect={select}
                references={skill.references}
              />
            </Stack>
            {/* What SKILL.md says on the left, the facts in a narrow column; neither is stretched. */}
            <Stack
              direction={beside ? 'vertical' : { base: 'vertical', md: 'horizontal' }}
              align="stretch"
              gap="comfortable"
              {...(beside && { maxWidth: 'compact' as const, minWidth: 'compact' as const })}
            >
              {(!!skill.references?.length || !!skill.frontmatter?.length) && (
                <Stack gap="comfortable" grow={!beside} minWidth="none" maxWidth="full">
                  {!!skill.references?.length && (
                    <SkillReferencesCard references={skill.references} onShow={show} />
                  )}
                  {!!skill.frontmatter?.length && (
                    <SkillFrontmatterCard entries={skill.frontmatter} />
                  )}
                </Stack>
              )}
              <Stack
                gap="comfortable"
                shrink
                maxWidth={{ base: 'full', md: 'compact' }}
                minWidth={{ base: 'full', md: 'compact' }}
              >
                <SkillBundlesCard skill={skill} bundles={holding} error={bundlesError} />
                <SkillDetailsCard skill={skill} marketplace={marketplace} stored={!!stored} />
                <SkillToolsCard tools={skill.tools} />
                {!!skill.omitted?.length && <SkillOmittedCard omitted={skill.omitted} />}
              </Stack>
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
