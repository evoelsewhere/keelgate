'use client';

/** @tier 3 — catalogs-scoped. A bundle's plugin as a row of a card: on the bundle page and in the wizard's review. */

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Button, Separator, Stack, Text } from '@keelgate/hades';
import { RowActionIcon, rowPress } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { BundlePlugin } from '@keelgate/shared/api';
import { lossLine, pluginKey, pluginTitle, serverCounts } from './bundle-items';
import { holdsLine, pluginStates } from './plugin-words';
import { StateLine } from './state-line';

const ANYWHERE = { overflowWrap: 'anywhere' } as const;

/** Title and version over what it holds, what waits and what a harness leaves out. */
function PluginName({ plugin, href }: { plugin: BundlePlugin; href?: string }) {
  const loss = lossLine(plugin);
  return (
    <Stack gap="tight" grow minWidth="none">
      <Stack direction="horizontal" align="baseline" gap="snug" minWidth="none" wrap>
        {href === undefined ? (
          <Text as="span" size="supporting" weight="emphasis" style={ANYWHERE}>
            {pluginTitle(plugin)}
          </Text>
        ) : (
          // The name is the link a keyboard uses; a press elsewhere on the row does the same.
          <Text asChild size="supporting" weight="emphasis" style={ANYWHERE}>
            <Link href={href}>{pluginTitle(plugin)}</Link>
          </Text>
        )}
        {(plugin.version || plugin.commit) && (
          <Text as="span" size="caption" color="subtle" tabular>
            {plugin.version ? `version ${plugin.version}` : `commit ${plugin.commit.slice(0, 7)}`}
          </Text>
        )}
      </Stack>
      <Text size="caption" color="muted">
        {holdsLine(plugin.counts)}
      </Text>
      {plugin.missing ? (
        <StateLine status="error">No longer in its source. Agents do not get it.</StateLine>
      ) : (
        pluginStates({ programs: plugin.programs, servers: serverCounts(plugin) }).map((state) => (
          <StateLine key={state.words} status={state.status}>
            {state.words}
          </StateLine>
        ))
      )}
      {loss && !plugin.missing && (
        <Text size="caption" color="subtle">
          {loss}
        </Text>
      )}
    </Stack>
  );
}

export function BundlePluginRow({
  plugin,
  onRemove,
  removeBlocked,
}: {
  plugin: BundlePlugin;
  onRemove?: (p: BundlePlugin) => void;
  /** Why it cannot be removed, shown under the row. */
  removeBlocked?: string;
}) {
  const router = useRouter();
  const href = APP_ROUTES.catalogs.plugin(plugin.source, plugin.name);
  return (
    <Stack
      direction="horizontal"
      align="start"
      gap="snug"
      paddingInline="relaxed"
      paddingBlock="cozy"
      onClick={rowPress(() => router.push(href))}
      style={{ cursor: 'pointer' }}
      data-slot="bundle-plugin"
    >
      <PluginName plugin={plugin} href={href} />
      {onRemove && (
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`Remove ${pluginTitle(plugin)}`}
          disabled={!!removeBlocked}
          {...(removeBlocked && { title: removeBlocked })}
          onClick={() => onRemove(plugin)}
        >
          <RowActionIcon name="close" size="xs" />
        </Button>
      )}
    </Stack>
  );
}

/** Plugins as dense lines with full-width rules between them, for the wizard's review card. */
export function BundlePluginLines({ plugins }: { plugins: BundlePlugin[] }) {
  return plugins.map((p, i) => (
    <Stack key={pluginKey(p)} gap="none">
      {i > 0 && <Separator />}
      <Stack paddingInline="relaxed" paddingBlock="cozy" minWidth="none">
        <PluginName plugin={p} />
      </Stack>
    </Stack>
  ));
}
