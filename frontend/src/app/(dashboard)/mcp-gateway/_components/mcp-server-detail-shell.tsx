'use client';

/** @tier 3 — mcp-gateway-scoped. Client boundary for one server's detail view. */

import type { McpCatalogTool } from '@keelgate/shared/api';
import { McpServerDetailPage } from './mcp-server-detail-page';
import type { McpServerRow } from '../_types';

interface McpServerDetailShellProps {
  serverSlug: string;
  server: McpServerRow | null;
  tools: McpCatalogTool[];
  error: string | null;
  apiAuthoring?: boolean;
}

export function McpServerDetailShell({
  serverSlug,
  server,
  tools,
  error,
  apiAuthoring,
}: McpServerDetailShellProps) {
  return (
    <McpServerDetailPage
      serverSlug={serverSlug}
      server={server}
      tools={tools}
      error={error}
      apiAuthoring={apiAuthoring}
    />
  );
}
