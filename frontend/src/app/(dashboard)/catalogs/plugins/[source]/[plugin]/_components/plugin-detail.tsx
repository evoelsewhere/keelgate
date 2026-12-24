'use client';

/**
 * @tier 3 — catalogs/plugins-scoped. One plugin: what an agent gets from it first, then each kind of
 * part, its files and the bundles that hold it.
 */

import { useCallback, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Alert, Anchor, Button, Icon, NativeSelect, NavItem, Stack, Text } from '@keelgate/hades';
import { PageHeader, useMinWidth, type PageFact } from '@keelgate/components';
import { NewTabLink } from '@keelgate/components/links';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Marketplace, PluginDetail, PluginDetailComponent } from '@keelgate/shared/api';
import { useHasScope } from '../../../../../_components/permissions-provider';
import { FileBrowser, useSelectedFile } from '../../../../_components/file-browser/file-browser';
import { HOOK_WARNING } from '../../../../_components/runs-in';
import { toBundlePlugin } from '../../../../_components/bundle-items';
import { BundleWizard } from '../../../../_components/bundle-wizard';
import { LoadErrorAlert } from '../../../../_components/load-error-alert';
import { updateBundle } from '../../../../_services/skills-api';
import { fetchPluginFile } from '../../../../_services/plugins-api';
import { BUNDLES_WRITE_SCOPE, SKILLS_WRITE_SCOPE, type BundleRow } from '../../../../_types';
import { AddPluginToBundle } from './add-plugin-to-bundle';
import { Section, State, sectionId, WRAP } from './parts';
import { PluginOptions } from './plugin-options';
import {
  PluginBundles,
  PluginDependencies,
  PluginOtherParts,
  PluginSkills,
  PluginTexts,
  otherNames,
} from './plugin-parts';
import { PluginPrograms } from './plugin-programs';
import { PluginServers } from './plugin-servers';
import {
  decisionsOf,
  formatName,
  isOtherPart,
  isProgram,
  isRemoteServer,
  supportRows,
} from './plugin-words';
import { SupportMatrix } from './support-matrix';
import { useSectionSpy } from './use-section-spy';

export interface PluginDetailViewProps {
  plugin: PluginDetail;
  bundles: BundleRow[];
  /** Why the bundles could not be loaded. */
  bundlesError?: string | undefined;
  /** The tenant's MCP servers by name; undefined while they cannot be read. */
  servers?: string[] | undefined;
  /** Those of them that the console cannot edit. */
  fileServers?: string[] | undefined;
  /** The catalog of the New bundle wizard. */
  marketplaces?: Marketplace[];
}

interface SectionSpec {
  id: string;
  title: string;
  /** A shorter title for the list of sections. */
  short?: string;
  count?: number;
  note?: React.ReactNode;
  content: React.ReactNode;
}

const encodePath = (path: string) => path.split('/').map(encodeURIComponent).join('/');

/** The plugin's folder on its host. */
function sourceUrl({ githubWebUrl, repository, folder }: PluginDetail) {
  const root = `${githubWebUrl}/${encodePath(repository)}`;
  return folder ? `${root}/tree/HEAD/${encodePath(folder)}` : root;
}

const external = (href: string, children: React.ReactNode) =>
  /^https?:\/\//i.test(href) ? (
    <Anchor href={href} target="_blank" rel="noopener noreferrer">
      {children}
    </Anchor>
  ) : (
    children
  );

function facts(plugin: PluginDetail): PageFact[] {
  const { author } = plugin;
  return [
    ...(plugin.version ? [{ label: 'Version', value: `v${plugin.version}` }] : []),
    ...(plugin.format
      ? [{ label: 'Format', value: `Written for ${formatName(plugin.format)}` }]
      : []),
    ...(author?.name
      ? [
          {
            label: 'Author',
            value: <>By {author.url ? external(author.url, author.name) : author.name}</>,
          },
        ]
      : []),
    ...(plugin.license ? [{ label: 'License', value: `License ${plugin.license}` }] : []),
    {
      label: 'Source',
      value: (
        <Anchor asChild>
          <Link href={APP_ROUTES.catalogs.source(plugin.source)}>
            {plugin.sourceName || plugin.source}
          </Link>
        </Anchor>
      ),
    },
    ...(plugin.homepage
      ? [{ label: 'Homepage', value: external(plugin.homepage, 'Homepage') }]
      : []),
  ];
}

export function PluginDetailView({
  plugin: loaded,
  bundles,
  bundlesError,
  servers,
  fileServers,
  marketplaces = [],
}: PluginDetailViewProps) {
  const router = useRouter();
  const [creating, setCreating] = useState(false);
  // Every write answers with the plugin as it is now.
  const [plugin, setPlugin] = useState(loaded);
  const [seen, setSeen] = useState(loaded);
  if (seen !== loaded) {
    setSeen(loaded);
    setPlugin(loaded);
  }
  const canWrite = useHasScope(SKILLS_WRITE_SCOPE);
  const canBundle = useHasScope(BUNDLES_WRITE_SCOPE) && !bundlesError;
  const [holding, setHolding] = useState(loaded.bundles);
  const [adding, setAdding] = useState(false);
  const [bundleError, setBundleError] = useState<string>();
  const { path: file, line, select } = useSelectedFile();
  const wide = useMinWidth(1024);
  const { source, name } = plugin;

  const loadFile = useCallback(
    (path: string, signal: AbortSignal) => fetchPluginFile(source, name, path, signal),
    [source, name],
  );

  async function addTo(bundle: BundleRow) {
    setAdding(true);
    setBundleError(undefined);
    const res = await updateBundle(bundle.slug, { add_plugins: [{ source, name }] });
    setAdding(false);
    if (res.error) setBundleError(`${bundle.name}: ${res.error.message}`);
    else setHolding((prev) => [...prev, { slug: bundle.slug, name: bundle.name }]);
  }

  const of = (is: (part: PluginDetailComponent) => boolean) => plugin.components.filter(is);
  const byKind = (kind: string) => of((part) => part.kind === kind);
  const openFile = (path: string) => {
    select(path);
    document.getElementById(sectionId('files'))?.scrollIntoView?.({ block: 'start' });
  };

  const remote = of(isRemoteServer);
  const programs = of(isProgram);
  const commands = byKind('command');
  const agents = byKind('agent');
  const rules = byKind('rule');
  const others = of(isOtherPart);
  const texts = (parts: PluginDetailComponent[]) => (
    <PluginTexts plugin={name} parts={parts} onOpenFile={openFile} />
  );

  const sections: (SectionSpec | false)[] = [
    {
      id: 'gets',
      title: 'What an agent gets',
      short: 'Overview',
      content: (
        <Stack gap="snug" align="stretch">
          <SupportMatrix rows={supportRows(plugin, servers)} />
          {!!plugin.network?.length && (
            <Text size="caption" color="subtle" style={WRAP}>
              Its manifest says it calls {plugin.network.join(', ')}. What an agent may reach is
              still decided by its grants.
            </Text>
          )}
        </Stack>
      ),
    },
    !!plugin.options?.length && {
      id: 'options',
      title: 'Options',
      count: plugin.options?.length,
      content: <PluginOptions plugin={plugin} canWrite={canWrite} onSaved={setPlugin} />,
    },
    remote.length > 0 && {
      id: 'servers',
      title: 'Servers',
      count: remote.length,
      note: 'An agent reaches these through the tool gateway, which keeps their credentials. It gets their tools by grant.',
      content: (
        <PluginServers
          plugin={plugin}
          parts={remote}
          servers={servers}
          fileServers={fileServers}
          canWrite={canWrite}
          onSaved={setPlugin}
        />
      ),
    },
    programs.length > 0 && {
      id: 'programs',
      title: 'Programs',
      count: programs.length,
      note: (
        <>
          Nothing here runs until someone accepts it. It runs in the agent&apos;s sandbox, with what
          the agent may reach.
          {programs.some((p) => p.kind === 'hook') && ` ${HOOK_WARNING}`}
        </>
      ),
      content: (
        <PluginPrograms
          plugin={plugin}
          parts={programs}
          canWrite={canWrite}
          onSaved={setPlugin}
          onOpenFile={openFile}
        />
      ),
    },
    commands.length > 0 && {
      id: 'commands',
      title: 'Commands',
      count: commands.length,
      note: otherNames('command', name),
      content: texts(commands),
    },
    agents.length > 0 && {
      id: 'agents',
      title: 'Agents',
      count: agents.length,
      note: `${otherNames('agent', name)} Each runs on the run's model.${
        agents.some((agent) => agent.sourceFile)
          ? ' Made from TOML: only the name, description and instructions are used.'
          : ''
      }`,
      content: texts(agents),
    },
    rules.length > 0 && {
      id: 'rules',
      title: 'Rules',
      count: rules.length,
      note: 'Given to the agent as instructions.',
      content: texts(rules),
    },
    plugin.skills.length > 0 && {
      id: 'skills',
      title: 'Skills',
      count: plugin.skills.length,
      note: otherNames('skill', name),
      content: <PluginSkills plugin={plugin} onOpenFile={openFile} />,
    },
    others.length > 0 && {
      id: 'other',
      title: 'Other parts',
      count: others.length,
      note: 'Read and kept, and not used here.',
      content: <PluginOtherParts parts={others} />,
    },
    !!plugin.dependencies?.length && {
      id: 'dependencies',
      title: 'Dependencies',
      count: plugin.dependencies?.length,
      content: <PluginDependencies plugin={plugin} />,
    },
    (plugin.files.length > 0 || plugin.omitted.length > 0) && {
      id: 'files',
      title: 'Files',
      count: plugin.files.length,
      content: (
        <Stack gap="snug" align="stretch">
          {plugin.files.length > 0 && (
            <FileBrowser
              key={`${source}/${name}/${plugin.commit}`}
              label={`Files of ${plugin.title || name}`}
              files={plugin.files}
              loadFile={loadFile}
              selected={file}
              line={line}
              onSelect={select}
              defaultPath={plugin.readme || plugin.manifestPath}
            />
          )}
          {plugin.omitted.map((omitted) => (
            <Text key={omitted.path} size="supporting" color="muted" style={WRAP}>
              Left out: {omitted.path}. {omitted.reason}
            </Text>
          ))}
        </Stack>
      ),
    },
    {
      id: 'bundles',
      title: 'Bundles',
      count: bundlesError ? undefined : holding.length,
      content: bundlesError ? (
        <LoadErrorAlert
          title="The bundles did not load."
          error={{ status: 500, message: bundlesError }}
        />
      ) : (
        <PluginBundles bundles={holding} />
      ),
    },
  ];
  const shown = sections.filter((s): s is SectionSpec => !!s);
  const { current, jump } = useSectionSpy(shown.map((s) => s.id));
  const candidates = bundles.filter((b) => !holding.some((h) => h.slug === b.slug));
  const decisions = decisionsOf(plugin, servers);

  return (
    <Stack gap="comfortable" align="stretch">
      <PageHeader
        title={plugin.title || name}
        description={plugin.description}
        {...(plugin.updateAvailable && {
          status: (
            <State dot="degraded">
              <Anchor asChild>
                <Link href={APP_ROUTES.catalogs.source(source)}>Update available</Link>
              </Anchor>
            </State>
          ),
        })}
        facts={facts(plugin)}
        {...(canBundle && {
          primaryAction: (
            <AddPluginToBundle
              candidates={candidates}
              onAdd={(bundle) => void addTo(bundle)}
              onNew={() => setCreating(true)}
              disabled={adding}
            />
          ),
        })}
        {...(plugin.repository && {
          actions: (
            <Button asChild variant="outline" size="sm">
              <NewTabLink href={sourceUrl(plugin)}>
                <Icon name="external-link" size="xs" label="" />
                View source
              </NewTabLink>
            </Button>
          ),
        })}
      />

      {bundleError && <Alert variant="error">{bundleError}</Alert>}
      {!plugin.complete && (
        <Alert variant="warning">
          <Text size="supporting">
            Only its skills are here. Update or import it again to get its other parts, from{' '}
            <Anchor asChild>
              <Link href={APP_ROUTES.catalogs.source(source)}>its source</Link>
            </Anchor>
            .
          </Text>
        </Alert>
      )}
      {plugin.warnings?.map((warning) => (
        <Text key={warning} size="supporting" color="muted" style={WRAP}>
          {warning}
        </Text>
      ))}
      {decisions.length > 0 && (
        <Stack direction="horizontal" gap="comfortable" wrap align="baseline">
          {decisions.map((decision) => (
            <State key={decision.section} dot="degraded">
              <Anchor
                href={`#${sectionId(decision.section)}`}
                onClick={(event) => {
                  event.preventDefault();
                  jump(decision.section);
                }}
              >
                {decision.words}
              </Anchor>
            </State>
          ))}
        </Stack>
      )}

      <Stack
        direction={wide ? 'horizontal' : 'vertical'}
        align={wide ? 'start' : 'stretch'}
        gap="comfortable"
      >
        {wide ? (
          <Stack
            role="navigation"
            aria-label="Sections of the plugin"
            gap="tight"
            shrink
            style={{ position: 'sticky', top: 0, width: '12rem' }}
          >
            {shown.map(({ id, title, short, count }) => (
              <NavItem
                key={id}
                asChild
                state={current === id ? 'active' : 'default'}
                {...(count !== undefined && { badge: count })}
              >
                <Link
                  href={`#${sectionId(id)}`}
                  aria-current={current === id ? 'location' : undefined}
                  onClick={(event) => {
                    event.preventDefault();
                    jump(id);
                  }}
                >
                  {short ?? title}
                </Link>
              </NavItem>
            ))}
          </Stack>
        ) : (
          <NativeSelect
            aria-label="Sections of the plugin"
            value={current}
            onChange={(event) => jump(event.target.value)}
          >
            {shown.map(({ id, title, short, count }) => (
              <option key={id} value={id}>
                {short ?? title}
                {count === undefined ? '' : ` (${count})`}
              </option>
            ))}
          </NativeSelect>
        )}
        <Stack gap="spacious" grow minWidth="none" align="stretch">
          {shown.map((section) => (
            <Section key={section.id} id={section.id} title={section.title} note={section.note}>
              {section.content}
            </Section>
          ))}
        </Stack>
      </Stack>

      {creating && (
        <BundleWizard
          marketplaces={marketplaces}
          initialPlugins={[toBundlePlugin(plugin)]}
          onClose={() => setCreating(false)}
          onSaved={(bundle) => router.push(APP_ROUTES.catalogs.bundle(bundle.slug))}
        />
      )}
    </Stack>
  );
}
