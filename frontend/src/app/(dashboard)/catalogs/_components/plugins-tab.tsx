'use client';

/** @tier 3 — catalogs-scoped. The Catalogs page's Plugins tab. */

import { useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import { Anchor, Card, EmptyState, Skeleton, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { PluginSummary } from '@keelgate/shared/api';
import { fetchPlugins } from '../_services/plugins-api';
import type { SkillsLoadError } from '../_types';
import { LoadErrorAlert } from './load-error-alert';

export function PluginsTab() {
  const [plugins, setPlugins] = useState<PluginSummary[] | null>(null);
  const [error, setError] = useState<SkillsLoadError | null>(null);

  const load = useCallback(
    () =>
      fetchPlugins().then((res) => {
        setError(res.error);
        if (!res.error) setPlugins(res.data);
      }),
    [],
  );
  useEffect(() => {
    void load();
  }, [load]);

  if (error) {
    return (
      <LoadErrorAlert title="The plugins did not load" error={error} onRetry={() => void load()} />
    );
  }
  if (!plugins) {
    return (
      <Stack gap="snug" role="status" aria-label="Loading plugins">
        <Skeleton shape="block" size="xl" />
        <Skeleton shape="block" size="xl" />
      </Stack>
    );
  }
  if (plugins.length === 0) {
    return (
      <EmptyState
        icon="box"
        title="No plugins yet"
        description="Plugins that are imported or uploaded show here."
      />
    );
  }
  return (
    <Card column divide>
      {plugins.map((plugin) => (
        <Stack
          key={`${plugin.source}/${plugin.name}`}
          gap="tight"
          paddingInline="comfortable"
          paddingBlock="cozy"
        >
          <Text size="supporting" weight="emphasis" truncate>
            <Anchor asChild>
              <Link href={APP_ROUTES.catalogs.plugin(plugin.source, plugin.name)}>
                {plugin.title || plugin.name}
              </Link>
            </Anchor>
          </Text>
          <Text size="caption" color="muted">
            {plugin.description}
          </Text>
        </Stack>
      ))}
    </Card>
  );
}
