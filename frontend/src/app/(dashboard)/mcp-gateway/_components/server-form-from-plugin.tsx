'use client';

/**
 * @tier 3 — mcp-gateway-scoped, used by integrations-tabs. The MCP server form filled in from a
 * plugin's remote server. Every secret field is empty: a plugin carries no credential. Saving records
 * which MCP server the plugin's server was connected as, and returns to the plugin.
 */

import { useCallback, useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Button,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { headerRow } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type {
  PluginConnectionHeader,
  PluginDetail,
  PluginDetailComponent,
} from '@keelgate/shared/api';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { LoadErrorAlert } from '../../catalogs/_components/load-error-alert';
import { connectPluginServer, fetchPlugin } from '../../catalogs/_services/plugins-api';
import {
  connectionOf,
  isRemoteServer,
} from '../../catalogs/plugins/[source]/[plugin]/_components/plugin-words';
import type { SkillsLoadError } from '../../catalogs/_types';
import type { McpServerRow } from '../_types';
import {
  FILE_MANAGED,
  consoleEditable,
  formOfServer,
  nameFrom,
  newServerForm,
  type ServerForm,
} from './server-form';
import { ServerFormDialog, type ServerPrefill } from './server-form-dialog';

/** `<source>/<plugin>/<server>`, as the address carries it. */
export function parseAdd(add: string) {
  const [source, plugin, ...rest] = add.split('/');
  const server = rest.join('/');
  return source && plugin && server ? { source, plugin, server } : undefined;
}

/** The server's address and headers, with nothing secret filled. */
export function prefillForm(
  plugin: PluginDetail,
  part: PluginDetailComponent,
  taken: Set<string>,
): { form: ServerForm; secrets: Record<string, string> } {
  const headers: PluginConnectionHeader[] = part.filled?.headers ?? part.server?.headers ?? [];
  const plain = nameFrom(part.name);
  const secrets: Record<string, string> = {};
  for (const header of headers) {
    if (header.credential && header.label) secrets[header.name] = header.label;
  }
  return {
    secrets,
    form: {
      ...newServerForm(),
      displayName: part.name,
      // Two plugins often name their server alike.
      name: taken.has(plain) ? nameFrom(`${plugin.name}-${part.name}`) : plain,
      endpoint: part.filled?.url ?? part.server?.url ?? '',
      auth: headers.filter((h) => h.credential).map((h) => headerRow(h.name, h.prefix)),
      headers: headers
        .filter((h) => !h.credential)
        .map((h) => headerRow(h.name, '', h.value ?? '')),
    },
  };
}

interface Props {
  add: string;
  servers: McpServerRow[];
  apiAuthoring?: boolean | undefined;
}

export function ServerFormFromPlugin({ add, servers, apiAuthoring = true }: Props) {
  const router = useRouter();
  const holdsWrite = useHasScope('platform:mcp-servers:write');
  const locked = useTenantLocked();
  const wanted = parseAdd(add);
  const [plugin, setPlugin] = useState<PluginDetail>();
  const [failure, setFailure] = useState<SkillsLoadError | undefined>(
    wanted ? undefined : { status: 404, message: 'This address names no plugin server.' },
  );
  const [attempt, setAttempt] = useState(0);
  const [closed, setClosed] = useState(false);
  /** The MCP server was saved and the plugin could not record it. */
  const [unrecorded, setUnrecorded] = useState<{ name: string; message: string }>();
  // The list the form was opened with: saving must not change what the form holds.
  const [list] = useState(servers);
  const source = wanted?.source;
  const name = wanted?.plugin;

  useEffect(() => {
    if (!source || !name) return;
    let gone = false;
    void fetchPlugin(source, name).then((res) => {
      if (gone) return;
      if (res.data) setPlugin(res.data);
      else setFailure(res.error);
    });
    return () => {
      gone = true;
    };
  }, [source, name, attempt]);

  const close = useCallback(() => {
    setClosed(true);
    const url = new URL(window.location.href);
    url.searchParams.delete('add');
    window.history.replaceState(null, '', url);
  }, []);

  if (closed) return null;

  const part = plugin?.components.find((c) => isRemoteServer(c) && c.name === wanted?.server);
  const connection =
    part &&
    connectionOf(
      part,
      list.map((s) => s.name),
    );

  async function record(server: string) {
    if (!wanted || !connection?.digest) return;
    const res = await connectPluginServer(wanted.source, wanted.plugin, wanted.server, {
      server,
      digest: connection.digest,
    });
    if (res.error) setUnrecorded({ name: server, message: res.error.message });
    else router.push(APP_ROUTES.catalogs.plugin(wanted.source, wanted.plugin));
  }

  const message = (title: string, body: React.ReactNode, action?: React.ReactNode) => (
    <Modal open onClose={close} size="md">
      <ModalHeader title={title} />
      <ModalBody flushY>{body}</ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={close}>
          Close
        </Button>
        {action}
      </ModalFooter>
    </Modal>
  );
  const words = (text: string) => <Text size="supporting">{text}</Text>;

  if (unrecorded) {
    return message(
      'Server saved, not linked to the plugin',
      <Alert variant="error">{`${unrecorded.name} was saved. The plugin does not show it as connected: ${unrecorded.message}`}</Alert>,
      <Button size="sm" onClick={() => void record(unrecorded.name)}>
        Try again
      </Button>,
    );
  }
  if (failure) {
    return message(
      'Connect a plugin server',
      <LoadErrorAlert
        title="The plugin did not load."
        error={failure}
        {...(wanted && {
          onRetry: () => {
            setFailure(undefined);
            setAttempt((n) => n + 1);
          },
        })}
      />,
    );
  }
  if (!plugin) {
    return message(
      'Connect a plugin server',
      <Stack role="status" aria-label="Loading the plugin" gap="snug">
        <Skeleton shape="line" width="half" />
        <Skeleton shape="block" width="full" />
      </Stack>,
    );
  }
  if (!part || !connection) {
    return message(
      'Connect a plugin server',
      words(`${plugin.title || plugin.name} has no remote server named ${wanted?.server}.`),
    );
  }
  if (connection.state === 'impossible') {
    return message(
      `${part.name} cannot be connected`,
      words(connection.reason ?? part.blocked ?? 'The plugin does not give a usable address.'),
    );
  }
  if (connection.state === 'connected') {
    return message(
      `${part.name} is connected`,
      words(`It is the MCP server ${connection.server}.`),
    );
  }
  // Changed: the new address is reviewed on the server it was connected as. Where that one cannot
  // be edited here, the add form would only make a second server.
  const existing = list.find((s) => s.name === connection.server);
  if (connection.state === 'changed' && existing && !consoleEditable(existing)) {
    return message(`${part.name} changed`, words(FILE_MANAGED));
  }
  if (!holdsWrite || !apiAuthoring || locked) {
    return message(
      `Connect ${part.name}`,
      words(
        !holdsWrite
          ? 'Adding an MCP server needs the platform:mcp-servers:write permission.'
          : 'This tenant takes its MCP servers from the configuration, so declare this one there.',
      ),
    );
  }

  const editable = existing && consoleEditable(existing) ? existing.item : undefined;
  const { form, secrets } = prefillForm(plugin, part, new Set(list.map((s) => s.name)));
  const prefill: ServerPrefill = {
    secrets,
    form: editable
      ? {
          ...formOfServer(editable),
          endpoint: form.endpoint,
          auth: form.auth,
          headers: form.headers,
        }
      : form,
    note: `Filled from the plugin ${plugin.title || plugin.name}. A plugin carries no secret: enter each one yourself.`,
  };

  return (
    <ServerFormDialog
      {...(editable && { server: editable })}
      prefill={prefill}
      onClose={close}
      onSaved={(server) => void record(server)}
    />
  );
}
