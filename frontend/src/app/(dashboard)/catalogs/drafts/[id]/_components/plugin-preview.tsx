'use client';

/**
 * @tier 3 — catalogs/drafts-scoped. A previewed plugin laid out as its page will be: what an agent
 * gets, what it runs, what it connects to, its parts and its files.
 */

import { useCallback, useId, useRef, useState } from 'react';
import { Card, Stack, Text } from '@keelgate/hades';
import type { PluginDetail, PluginDetailComponent, SkillDraftPlugin } from '@keelgate/shared/api';
import { FileBrowser, type FileChange } from '../../../_components/file-browser/file-browser';
import { HARNESS_IDS } from '../../../_components/plugin-words';
import { HOOK_WARNING } from '../../../_components/runs-in';
import { fetchDraftFile } from '../../../_services/sources-api';
import {
  PluginOtherParts,
  PluginTexts,
} from '../../../plugins/[source]/[plugin]/_components/plugin-parts';
import {
  isOtherPart,
  isProgram,
  isRemoteServer,
  supportRows,
} from '../../../plugins/[source]/[plugin]/_components/plugin-words';
import { SupportMatrix } from '../../../plugins/[source]/[plugin]/_components/support-matrix';
import { hasHook, ProgramChoice, ProgramList } from './program-choice';

/** A heading, a sentence where one is needed, and the content. */
export function PreviewSection({
  title,
  note,
  level = 2,
  children,
}: {
  title: string;
  note?: React.ReactNode;
  /** Of the heading: 3 below the name of a plugin. */
  level?: 2 | 3;
  children: React.ReactNode;
}) {
  const id = useId();
  return (
    <Stack role="region" aria-labelledby={id} gap="snug" align="stretch" minWidth="none">
      <Stack gap="tight">
        <Text id={id} size="supporting" weight="strong" role="heading" aria-level={level}>
          {title}
        </Text>
        {note && (
          <Text size="caption" color="muted">
            {note}
          </Text>
        )}
      </Stack>
      {children}
    </Stack>
  );
}

function Line({ name, children }: { name: string; children: React.ReactNode }) {
  return (
    <Stack gap="tight" paddingInline="comfortable" paddingBlock="cozy" minWidth="none">
      <Text size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
        {name}
      </Text>
      {children}
    </Stack>
  );
}

function Servers({ parts }: { parts: PluginDetailComponent[] }) {
  return (
    <Card column divide>
      {parts.map((part) => (
        <Line key={part.id} name={part.name}>
          <Text size="caption" mono style={{ overflowWrap: 'anywhere' }}>
            {(part.filled ?? part.server)!.url}
          </Text>
          {(part.filled?.headers ?? part.server?.headers)?.map((h) => (
            <Text key={h.name} size="caption" mono color="muted">
              {h.name}: {h.credential ? '<secret>' : h.value}
            </Text>
          ))}
          {part.problem && (
            <Text size="caption" color="status-error">
              {part.problem}
            </Text>
          )}
        </Line>
      ))}
    </Card>
  );
}

function Options({ plugin }: { plugin: SkillDraftPlugin }) {
  return (
    <Card column divide>
      {plugin.options!.map((o) => (
        <Line key={o.key} name={o.title}>
          <Text size="caption" color="muted">
            {[o.required ? 'Required' : 'Optional', o.sensitive ? 'a secret' : o.type].join(', ')}.
            {o.description ? ` ${o.description}` : ''}
          </Text>
        </Line>
      ))}
    </Card>
  );
}

export interface ProgramChoices {
  accepted: readonly string[];
  onAccept: (id: string, accept: boolean) => void;
  /** Why nothing can be accepted here. */
  refused?: string | undefined;
}

interface Props {
  draftId: string;
  plugin: SkillDraftPlugin;
  choices: ProgramChoices;
  /** The skills, which the caller draws with their own boxes. */
  skills?: React.ReactNode;
  changes?: Record<string, FileChange>;
}

export function PluginPreview({ draftId, plugin, choices, skills, changes }: Props) {
  const [selected, setSelected] = useState<string>();
  const filesRef = useRef<HTMLDivElement>(null);
  const parts = plugin.components ?? [];
  const files = plugin.files ?? [];
  const paths = new Set(files.map((f) => f.path));
  const loadFile = useCallback(
    (path: string) => fetchDraftFile(draftId, plugin.name, '', path),
    [draftId, plugin.name],
  );
  const openFile = (path: string) => {
    setSelected(path);
    filesRef.current?.scrollIntoView?.({ block: 'start' });
  };

  const programs = parts.filter(isProgram);
  const remote = parts.filter(isRemoteServer);
  const texts = (kind: string) => parts.filter((p) => p.kind === kind);
  const others = parts.filter(isOtherPart);
  const yes = HARNESS_IDS.map((harness) => ({ harness, state: 'yes' as const }));
  const rows = supportRows({
    skills: plugin.skills,
    skillUses: yes,
    components: parts,
  } as unknown as PluginDetail);
  const omitted = plugin.omitted ?? [];

  return (
    <Stack gap="comfortable" align="stretch" minWidth="none">
      {programs.length > 0 && (
        <PreviewSection
          title="Programs"
          note={`Nothing here runs until someone accepts it. Accept now, or later on the plugin's page. A program runs in the agent's sandbox and can run any file of the plugin.${hasHook(programs) ? ` ${HOOK_WARNING}` : ''}`}
        >
          <ProgramList
            parts={programs}
            render={(part) => (
              <ProgramChoice
                key={part.id}
                draftId={draftId}
                plugin={plugin.name}
                part={part}
                files={paths}
                options={plugin.options}
                accepted={choices.accepted.includes(part.id)}
                onAccept={(on) => choices.onAccept(part.id, on)}
                refused={choices.refused}
              />
            )}
          />
        </PreviewSection>
      )}
      {!!plugin.options?.length && (
        <PreviewSection
          title="Options"
          note="Fill them in on the plugin's page. A secret is entered where the server is connected."
        >
          <Options plugin={plugin} />
        </PreviewSection>
      )}
      {remote.length > 0 && (
        <PreviewSection
          title="Servers"
          note="Connect them on the plugin's page after the import. The import gives no agent a tool."
        >
          <Servers parts={remote} />
        </PreviewSection>
      )}
      {parts.length > 0 && (
        <PreviewSection title="What an agent gets">
          <SupportMatrix rows={rows} />
          {!!plugin.network?.length && (
            <Text size="caption" color="subtle">
              Its manifest says it calls {plugin.network.join(', ')}. What an agent may reach is
              still decided by its grants.
            </Text>
          )}
        </PreviewSection>
      )}
      {(
        [
          ['command', 'Commands'],
          ['agent', 'Subagents'],
          ['rule', 'Rules'],
        ] as const
      ).map(
        ([kind, title]) =>
          texts(kind).length > 0 && (
            <PreviewSection key={kind} title={title}>
              <PluginTexts plugin={plugin.name} parts={texts(kind)} onOpenFile={openFile} />
            </PreviewSection>
          ),
      )}
      {skills}
      {others.length > 0 && (
        <PreviewSection title="Other parts" note="Read and kept, and not used here.">
          <PluginOtherParts parts={others} />
        </PreviewSection>
      )}
      {(files.length > 0 || omitted.length > 0) && (
        <PreviewSection title="Files">
          <Stack ref={filesRef} gap="snug" align="stretch" minWidth="none">
            {files.length > 0 && (
              <FileBrowser
                key={plugin.commit}
                label={`Files of ${plugin.title || plugin.name}`}
                files={files}
                loadFile={loadFile}
                selected={selected}
                onSelect={setSelected}
                defaultPath={plugin.readme || plugin.manifestPath}
                {...(changes && { changes })}
              />
            )}
            {omitted.map((o) => (
              <Text key={o.path} size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
                Left out: {o.path}. {o.reason}
              </Text>
            ))}
          </Stack>
        </PreviewSection>
      )}
    </Stack>
  );
}
