'use client';

/**
 * @tier 3 — catalogs/drafts-scoped. The hooks and local servers of a previewed plugin: what each does,
 * the exact command, the files it runs and the choice to accept it now. The choice opens only once
 * command and files are on screen. What can run nowhere is folded away at the end.
 */

import { useState } from 'react';
import { Button, Card, Checkbox, CodeBlock, Skeleton, Stack, Text } from '@keelgate/hades';
import type { PluginDetailComponent, PluginOption, SkillFileChange } from '@keelgate/shared/api';
import { FileDiff } from '../../../_components/file-diff';
import { LoadErrorAlert } from '../../../_components/load-error-alert';
import { outsideLine, runsInLine } from '../../../_components/runs-in';
import { plural } from '../../../_components/skill-format';
import { ProgramSettings } from '../../../_components/program-settings';
import { StateLine } from '../../../_components/state-line';
import { fetchDraftFile } from '../../../_services/sources-api';
import type { SkillsLoadError } from '../../../_types';
import { visible } from '../../../_utils/visible';
import {
  commandLine,
  eventWords,
  programSettings,
  scriptsOf,
} from '../../../plugins/[source]/[plugin]/_components/plugin-words';

interface Props {
  draftId: string;
  plugin: string;
  part: PluginDetailComponent;
  /** Every file of the plugin. */
  files: ReadonlySet<string>;
  options?: PluginOption[] | undefined;
  accepted: boolean;
  onAccept: (accept: boolean) => void;
  /** Why it cannot be accepted here, such as a missing permission. */
  refused?: string | undefined;
  /** An update: the program was accepted, and this version ends that. */
  ends?: boolean;
  /** An update: the changed files, shown as changed lines. */
  changes?: SkillFileChange[] | undefined;
}

const acceptable = (part: PluginDetailComponent) =>
  !!part.acceptance &&
  !part.problem &&
  !!commandLine(part) &&
  part.uses.some((u) => u.state !== 'no');

/** Whether a hook among them can run, which the warning about hooks is said for. */
export const hasHook = (parts: PluginDetailComponent[]) =>
  parts.some((p) => p.kind === 'hook' && acceptable(p));

/** One card of programs; those that run nowhere are folded at its end. */
export function ProgramList({
  parts,
  render,
}: {
  parts: PluginDetailComponent[];
  render: (part: PluginDetailComponent) => React.ReactNode;
}) {
  const [all, setAll] = useState(false);
  const off = parts.filter((p) => !acceptable(p));
  return (
    <Card column divide>
      {parts.filter(acceptable).map(render)}
      {all && off.map(render)}
      {off.length > 0 && (
        <Stack direction="horizontal" paddingInline="snug" paddingBlock="snug">
          <Button variant="ghost" size="xs" aria-expanded={all} onClick={() => setAll(!all)}>
            {all ? 'Hide' : 'Show'} {plural(off.length, 'program')} that cannot run
          </Button>
        </Stack>
      )}
    </Card>
  );
}

type Load =
  | { status: 'idle' | 'loading' }
  | { status: 'error'; error: SkillsLoadError }
  | { status: 'ready'; texts: { path: string; content: string }[] };

export function ProgramChoice({
  draftId,
  plugin,
  part,
  files,
  options,
  accepted,
  onAccept,
  refused,
  ends = false,
  changes,
}: Props) {
  const [load, setLoad] = useState<Load>({ status: 'idle' });
  const command = commandLine(part);
  const scripts = scriptsOf(part, new Set(files));
  const read = scripts.length === 0 || load.status === 'ready';
  const diffOf = (path: string) => changes?.find((c) => c.path === path);
  const changed = scripts.some(diffOf);
  const outside = outsideLine(command.split(/\s+/).filter(Boolean), scripts.length);

  async function show() {
    setLoad({ status: 'loading' });
    const answers = await Promise.all(
      scripts
        .filter((path) => !diffOf(path))
        .map(async (path) => ({ path, res: await fetchDraftFile(draftId, plugin, '', path) })),
    );
    const failed = answers.find((a) => a.res.error);
    if (failed?.res.error) return setLoad({ status: 'error', error: failed.res.error });
    setLoad({
      status: 'ready',
      texts: answers.map(({ path, res }) => ({
        path,
        content: res.data!.content || 'This file is not text, or is too large to show.',
      })),
    });
  }

  return (
    <Stack
      gap="snug"
      paddingInline="comfortable"
      paddingBlock="cozy"
      align="stretch"
      minWidth="none"
      role="group"
      aria-label={part.name}
    >
      <Stack gap="tight">
        <Text size="supporting" weight="emphasis">
          {part.hook
            ? eventWords(part.hook.event, part.hook.matcher)
            : 'When an agent first uses its tools'}
        </Text>
        <Text size="caption" color="subtle" style={{ overflowWrap: 'anywhere' }}>
          {part.hook ? 'Hook' : 'Local MCP server'} {part.name}. {runsInLine(part.uses)}
        </Text>
      </Stack>
      {ends && (
        <StateLine status="degraded">
          Accepted before. This version ends the acceptance, so it stops running.
        </StateLine>
      )}
      {command ? (
        <CodeBlock text={command} wrap density="compact" />
      ) : (
        <Text size="caption" color="muted">
          {part.problem ?? 'It has no command.'}
        </Text>
      )}
      <ProgramSettings lines={programSettings(part, options)} />
      {scripts.length > 0 &&
        (load.status === 'ready' ? (
          scripts.map((path) => {
            const change = diffOf(path);
            if (change) return <FileDiff key={path} change={change} executable />;
            const text = load.texts.find((t) => t.path === path);
            return (
              <Stack key={path} gap="tight" align="stretch" minWidth="none">
                <Text size="caption" mono color="subtle">
                  {path}
                </Text>
                <Stack maxHeight="scroll-lg" overflow="auto">
                  <CodeBlock text={visible(text?.content ?? '')} wrap density="compact" />
                </Stack>
              </Stack>
            );
          })
        ) : load.status === 'error' ? (
          <LoadErrorAlert
            title="The files could not be read."
            error={load.error}
            onRetry={() => void show()}
          />
        ) : load.status === 'loading' ? (
          <Stack role="status" aria-label={`Loading the files of ${part.name}`}>
            <Skeleton shape="block" width="full" />
          </Stack>
        ) : (
          <Stack direction="horizontal">
            <Button variant="outline" size="xs" onClick={() => void show()}>
              Show {changed ? 'the changes of ' : ''}
              {scripts.length === 1 ? scripts[0] : plural(scripts.length, 'file')}
            </Button>
          </Stack>
        ))}
      {part.blocked && (
        <Text size="caption" color="muted">
          Stays off. {part.blocked}
        </Text>
      )}
      {acceptable(part) && (
        <Stack gap="tight">
          <Checkbox
            checked={accepted}
            disabled={!!refused || !read}
            onChange={onAccept}
            aria-label={`Accept ${part.name} now`}
          >
            <Text as="span" size="supporting">
              {ends ? 'Accept again now' : 'Accept now'}
            </Text>
          </Checkbox>
          {outside && (
            <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
              {outside}
            </Text>
          )}
          {(refused || !read) && (
            <Text size="caption" color="subtle">
              {refused ?? 'Show what it runs first.'}
            </Text>
          )}
        </Stack>
      )}
    </Stack>
  );
}
