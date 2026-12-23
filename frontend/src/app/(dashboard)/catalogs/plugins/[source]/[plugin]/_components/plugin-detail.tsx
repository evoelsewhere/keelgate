'use client';

/** @tier 3 — catalogs/plugins-scoped. One plugin: its header. */

import { PageHeader } from '@keelgate/components';
import type { PluginDetail } from '@keelgate/shared/api';

export function PluginDetailView({ plugin }: { plugin: PluginDetail }) {
  return <PageHeader title={plugin.title || plugin.name} description={plugin.description} />;
}
