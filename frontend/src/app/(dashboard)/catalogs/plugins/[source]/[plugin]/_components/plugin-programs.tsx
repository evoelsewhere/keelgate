'use client';

/**
 * @tier 3 — catalogs/plugins-scoped. The hooks and local servers of a plugin: the exact command of
 * each, and who accepted it. Nothing here runs until someone does.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  Code,
  CodeBlock,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
  type StatusDotProps,
} from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
import type { PluginDetail, PluginDetailComponent } from '@keelgate/shared/api';
import { putPluginPrograms } from '../../../../_services/plugins-api';
import { outsideLine, runsInLine } from '../../../../_components/runs-in';
import { plural } from '../../../../_components/skill-format';
import { FileLink, Row, Rows, State, WRAP } from './parts';
import { ProgramSettings } from '../../../../_components/program-settings';
import { commandLine, eventWords, programSettings, scriptsOf } from './plugin-words';

interface Props {
  plugin: PluginDetail;
  parts: PluginDetailComponent[];
  canWrite: boolean;
  onSaved: (plugin: PluginDetail) => void;
  onOpenFile: (path: string) => void;
}

/** The programs no harness runs, out of the way: there is nothing to decide about them. */
function NeverRun({ parts }: { parts: PluginDetailComponent[] }) {
  const [open, setOpen] = useState(false);
  const noun = parts.every((p) => p.hook) ? 'hook' : 'program';
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <Stack gap="snug" align="stretch">
        <Stack direction="horizontal">
          <CollapsibleTrigger asChild>
            <Button variant="muted" size="sm">
              <Icon name="chevron-right" size="xs" rotate={open ? 90 : 0} label="" />
              {plural(parts.length, noun)} that {parts.length === 1 ? 'does' : 'do'} not run here
            </Button>
          </CollapsibleTrigger>
        </Stack>
        <CollapsibleContent>
          <Rows>
            {parts.map((part) => (
              <Row key={part.id} label={part.name}>
                <Lead part={part} />
                {commandLine(part) && (
                  <Text size="caption" mono color="muted" style={WRAP}>
                    {commandLine(part)}
                  </Text>
                )}
                <Text size="caption" color="subtle">
                  {part.problem ??
                    part.uses.find((use) => use.note)?.note ??
                    'No harness here runs it.'}
                </Text>
              </Row>
            ))}
          </Rows>
        </CollapsibleContent>
      </Stack>
    </Collapsible>
  );
}

/** Whether any harness runs it, once accepted. */
const runnable = (part: PluginDetailComponent) => !!part.acceptance && !part.problem;

const whatItIs = (part: PluginDetailComponent) =>
  part.hook ? eventWords(part.hook.event, part.hook.matcher) : 'When an agent first uses its tools';

/** The name the plugin's files know it by. */
const technical = ({ hook, name }: PluginDetailComponent) =>
  hook
    ? `${name}${hook.timeoutSecs ? `, at most ${hook.timeoutSecs} seconds` : ''}`
    : `local MCP server ${name}`;

/** What the program runs that nobody can read on this page. */
const outsideOf = (part: PluginDetailComponent, files: Set<string>) =>
  outsideLine(commandLine(part).split(/\s+/).filter(Boolean), scriptsOf(part, files).length);

/** Waiting for a decision before accepted. */
const order = (part: PluginDetailComponent) => Number(part.acceptance!.accepted);

function Lead({ part }: { part: PluginDetailComponent }) {
  return (
    <Text size="supporting" weight="strong" style={WRAP}>
      {whatItIs(part)}{' '}
      <Text as="span" size="caption" color="subtle">
        {technical(part)}
      </Text>
    </Text>
  );
}

function Standing({ part }: { part: PluginDetailComponent }) {
  const acceptance = part.acceptance!;
  let dot: StatusDotProps['status'] = 'degraded';
  let words: React.ReactNode = 'Not accepted, so it does not run';
  if (acceptance.accepted) {
    dot = 'healthy';
    words = (
      <>
        Accepted{acceptance.acceptedBy && ` by ${acceptance.acceptedBy.name}`}
        {acceptance.acceptedAt && (
          <>
            {', '}
            <TimeAgo at={acceptance.acceptedAt} />
          </>
        )}
      </>
    );
  } else if (acceptance.outdated) {
    words = 'Changed since it was accepted. It does not run until someone accepts it again.';
  }
  return <State dot={dot}>{words}</State>;
}

function Program({
  part,
  files,
  settings,
  busy,
  canWrite,
  onAccept,
  onRevoke,
  onOpenFile,
}: {
  part: PluginDetailComponent;
  files: Set<string>;
  settings: string[];
  busy: boolean;
  canWrite: boolean;
  onAccept: () => void;
  onRevoke: () => void;
  onOpenFile: (path: string) => void;
}) {
  const command = commandLine(part);
  const scripts = scriptsOf(part, files);
  const outside = outsideOf(part, files);
  return (
    <Row label={part.name}>
      <Stack direction="horizontal" justify="between" align="start" gap="cozy" wrap>
        <Stack gap="tight" minWidth="none">
          <Lead part={part} />
          <Standing part={part} />
        </Stack>
        {canWrite && (
          <Stack direction="horizontal" align="center" justify="end" gap="cozy" wrap>
            {outside && (
              <Stack maxWidth="compact">
                <Text size="caption" color="muted">
                  {outside}
                </Text>
              </Stack>
            )}
            {part.acceptance!.accepted ? (
              <Button variant="outline" size="sm" disabled={busy} onClick={onRevoke}>
                Take back
              </Button>
            ) : (
              <Button variant="outline" size="sm" disabled={busy} onClick={onAccept}>
                Accept…
              </Button>
            )}
          </Stack>
        )}
      </Stack>
      <CodeBlock text={command} wrap />
      <ProgramSettings lines={settings} />
      {/* Someone who cannot accept it reads this too. */}
      {!canWrite && outside && (
        <Text size="caption" color="muted">
          {outside}
        </Text>
      )}
      {scripts.length > 0 && (
        <Stack direction="horizontal" gap="cozy" wrap align="center">
          {scripts.map((path) => (
            <FileLink key={path} path={path} onOpen={onOpenFile}>
              Read {path}
            </FileLink>
          ))}
        </Stack>
      )}
      <Text size="caption" color="muted">
        {runsInLine(part.uses)}
      </Text>
      {part.blocked && (
        <Text size="supporting" color="muted">
          Stays off. {part.blocked}
        </Text>
      )}
    </Row>
  );
}

export function PluginPrograms({ plugin, parts, canWrite, onSaved, onOpenFile }: Props) {
  const [asking, setAsking] = useState<PluginDetailComponent>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const files = new Set(plugin.files.map((f) => f.path));
  const decidable = parts.filter(runnable).sort((a, b) => order(a) - order(b));
  const never = parts.filter((part) => !runnable(part));

  async function put(body: Parameters<typeof putPluginPrograms>[2]) {
    setBusy(true);
    setError(undefined);
    const res = await putPluginPrograms(plugin.source, plugin.name, body);
    setBusy(false);
    if (res.error) {
      setError(
        res.error.status === 409
          ? 'The plugin changed since this page was loaded. Reload it and read the command again.'
          : res.error.message,
      );
      return;
    }
    setAsking(undefined);
    onSaved(res.data);
  }

  return (
    <Stack gap="snug" align="stretch">
      {error && !asking && <Alert variant="error">{error}</Alert>}
      {decidable.length > 0 && (
        <Rows>
          {decidable.map((part) => (
            <Program
              key={part.id}
              part={part}
              files={files}
              settings={programSettings(part, plugin.options)}
              busy={busy}
              canWrite={canWrite}
              onAccept={() => {
                setError(undefined);
                setAsking(part);
              }}
              onRevoke={() => void put({ revoke: [part.id] })}
              onOpenFile={onOpenFile}
            />
          ))}
        </Rows>
      )}
      {never.length > 0 && <NeverRun parts={never} />}
      {!canWrite && decidable.length > 0 && (
        <Text size="caption" color="subtle">
          Accepting a program needs the skills:write permission.
        </Text>
      )}
      {asking && (
        <Modal open onClose={() => setAsking(undefined)} size="lg">
          <ModalHeader title={`Accept ${asking.name}?`} />
          <ModalBody flushY>
            <Stack gap="cozy">
              <Text size="supporting">{whatItIs(asking)}, agents that have this plugin run:</Text>
              <CodeBlock text={commandLine(asking)} wrap />
              <ProgramSettings lines={programSettings(asking, plugin.options)} />
              {outsideOf(asking, files) && (
                <Text size="supporting">{outsideOf(asking, files)}</Text>
              )}
              <Text size="supporting" color="muted">
                It runs in the agent&apos;s sandbox, with what the agent may reach. A command can
                run any file of the plugin. All {plural(plugin.files.length, 'file')} can be read
                under <Code variant="inline">Files</Code> on this page.
              </Text>
              <Text size="supporting" color="muted">
                The acceptance ends when a file or an option of the plugin changes.
              </Text>
              {error && <Alert variant="error">{error}</Alert>}
            </Stack>
          </ModalBody>
          <ModalFooter>
            <Button variant="ghost" size="sm" disabled={busy} onClick={() => setAsking(undefined)}>
              Cancel
            </Button>
            <Button
              size="sm"
              disabled={busy}
              onClick={() =>
                void put({ accept: [{ id: asking.id, digest: asking.acceptance!.digest }] })
              }
            >
              {busy ? 'Accepting…' : 'Accept'}
            </Button>
          </ModalFooter>
        </Modal>
      )}
    </Stack>
  );
}
