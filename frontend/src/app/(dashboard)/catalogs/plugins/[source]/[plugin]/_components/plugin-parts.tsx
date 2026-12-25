'use client';

/** @tier 3 — catalogs/plugins-scoped. The parts that only need listing, and where the plugin goes. */

import Link from 'next/link';
import { Anchor, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { PluginDetail, PluginDetailComponent } from '@keelgate/shared/api';
import { plural } from '../../../../_components/skill-format';
import { FileLink, Row, Rows, State, WRAP } from './parts';
import { harnessNames, kindName } from './plugin-words';

type OpenFile = (path: string) => void;

/** How the other harnesses name these parts, said once for the whole list. */
export function otherNames(kind: 'skill' | 'command' | 'agent', plugin: string) {
  const [, codex, opencode, evo] = harnessNames(kind, plugin, 'name');
  const others = {
    skill: `Codex calls each ${codex!.value}, OpenCode and Evo by its name alone unless that is taken.`,
    command: `Codex calls each ${codex!.value}, OpenCode ${opencode!.value}. Evo uses the same name as Claude Code.`,
    agent:
      evo!.value === codex!.value
        ? `Codex, OpenCode and Evo call each ${codex!.value}.`
        : `Codex and OpenCode call each ${codex!.value}, Evo ${evo!.value}.`,
  }[kind];
  return `Named as Claude Code calls them. ${others}`;
}

function Title({ name, note, mono = false }: { name: string; note?: string; mono?: boolean }) {
  return (
    <Stack direction="horizontal" gap="snug" align="baseline" wrap>
      <Text size="supporting" weight="strong" mono={mono} style={WRAP}>
        {name}
      </Text>
      {note && (
        <Text as="span" size="caption" color="subtle">
          {note}
        </Text>
      )}
    </Stack>
  );
}

function Description({ text }: { text: string | undefined }) {
  return text ? (
    <Text size="supporting" color="muted" style={WRAP}>
      {text}
    </Text>
  ) : null;
}

/** Commands, agents and rules. */
export function PluginTexts({
  plugin,
  parts,
  onOpenFile,
}: {
  plugin: string;
  parts: PluginDetailComponent[];
  onOpenFile: OpenFile;
}) {
  return (
    <Rows>
      {parts.map((part) => {
        const note = part.command?.argumentHint
          ? `Takes ${part.command.argumentHint}`
          : part.rule
            ? part.rule.always
              ? 'Always on'
              : `For files ${part.rule.globs?.join(', ') ?? ''}`
            : part.agent?.tools?.length
              ? `Asks for ${part.agent.tools.join(', ')}`
              : undefined;
        const named =
          (part.kind === 'command' || part.kind === 'agent') && !part.problem
            ? harnessNames(part.kind, plugin, part.name)[0]!.value
            : part.name;
        return (
          <Row key={part.id} label={part.name}>
            <Title name={named} mono={named !== part.name} {...(note && { note })} />
            <Description text={part.description} />
            {part.problem && <State dot="error">{part.problem}</State>}
            <FileLink path={part.sourceFile ?? part.file} onOpen={onOpenFile} />
          </Row>
        );
      })}
    </Rows>
  );
}

export function PluginSkills({
  plugin,
  onOpenFile,
}: {
  plugin: PluginDetail;
  onOpenFile: OpenFile;
}) {
  const files = new Set(plugin.files.map((f) => f.path));
  return (
    <Rows>
      {plugin.skills.map((skill) => {
        const name = skill.name || skill.folder.split('/').at(-1)!;
        const entry = `${skill.folder}/SKILL.md`;
        const note = [
          skill.files ? plural(skill.files, 'other file') : '',
          skill.manualOnly ? 'only when asked for' : '',
        ]
          .filter(Boolean)
          .join(', ');
        return (
          <Row key={skill.path} label={name}>
            <Title name={skill.title || name} {...(note && { note })} />
            <Description text={skill.description} />
            <Text size="caption" mono color="muted" style={WRAP}>
              {harnessNames('skill', plugin.name, name)[0]!.value}
            </Text>
            <Stack direction="horizontal" gap="comfortable" align="center" wrap>
              {files.has(entry) && <FileLink path={entry} onOpen={onOpenFile} />}
              <Text size="caption">
                <Anchor asChild>
                  <Link
                    href={APP_ROUTES.catalogs.skill(plugin.source, skill.path)}
                    aria-label={`Skill page of ${skill.title || name}`}
                  >
                    Skill page
                  </Link>
                </Anchor>
              </Text>
            </Stack>
          </Row>
        );
      })}
    </Rows>
  );
}

export function PluginOtherParts({ parts }: { parts: PluginDetailComponent[] }) {
  return (
    <Rows>
      {parts.map((part) => (
        <Row key={part.id} label={part.name}>
          <Stack direction={{ base: 'vertical', md: 'horizontal' }} gap="snug">
            {/* A width, not a basis: on a phone the two are a column. */}
            <Stack
              maxWidth={{ base: 'full', md: 'compact' }}
              minWidth={{ base: 'none', md: 'compact' }}
            >
              <Title name={part.name} note={kindName(part.kind)} />
              <Text size="caption" mono color="subtle" style={WRAP}>
                {part.file}
              </Text>
            </Stack>
            <Text size="supporting" color="muted">
              {part.problem ?? part.uses[0]?.note ?? ''}
            </Text>
          </Stack>
        </Row>
      ))}
    </Rows>
  );
}

export function PluginDependencies({ plugin }: { plugin: PluginDetail }) {
  return (
    <Rows>
      {plugin.dependencies!.map((dependency) => (
        <Row key={`${dependency.marketplace ?? ''}/${dependency.name}`} label={dependency.name}>
          <Stack direction="horizontal" justify="between" align="center" gap="cozy" wrap>
            <Title
              name={dependency.name}
              note={[dependency.version, dependency.marketplace && `from ${dependency.marketplace}`]
                .filter(Boolean)
                .join(', ')}
            />
            <State dot={dependency.status === 'present' ? 'healthy' : 'degraded'}>
              {dependency.status === 'present' ? 'In the catalog' : 'Missing: import it too'}
            </State>
          </Stack>
        </Row>
      ))}
    </Rows>
  );
}

export function PluginBundles({ bundles }: { bundles: PluginDetail['bundles'] }) {
  if (bundles.length === 0) {
    return (
      <Text size="supporting" color="muted">
        In no bundle, so no agent gets it yet.
      </Text>
    );
  }
  return (
    <Rows>
      {bundles.map((bundle) => (
        <Row key={bundle.slug}>
          <Text size="supporting">
            <Anchor asChild>
              <Link href={APP_ROUTES.catalogs.bundle(bundle.slug)}>{bundle.name}</Link>
            </Anchor>
          </Text>
        </Row>
      ))}
    </Rows>
  );
}
