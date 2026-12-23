// The connections, MCP servers and OAuth clients as keelgate-agents lists them.
// Mirrors backend/internal/agents/console_items_list.go.

/** Who owns an item, and whether it is in service yet. */
export interface ItemMeta {
  managed_by: 'console' | 'file';
  /** `connecting` until a console item has been put into service. */
  state: 'connecting' | 'connected';
  /** Set only for an item that can be changed here. */
  version?: number;
  created_at?: string;
  updated_at?: string;
  credential_updated_at?: string;
}

export interface ConnectionHeader {
  name: string;
  prefix?: string;
}

export interface ConnectionConfig {
  headers?: ConnectionHeader[];
  placeholder_env?: string;
  git_basic_user?: string;
}

export interface ConnectionItem extends ItemMeta {
  name: string;
  adapter: string;
  actions: string[];
  baseline?: string[];
  qualifier?: { name: string; description: string } | null;
  integration?: string;
  base_host: string;
  ca_cert?: string;
  config?: ConnectionConfig;
}

export interface McpHeader {
  name: string;
  value: string;
}

export interface McpServerItem extends ItemMeta {
  name: string;
  display_name: string;
  endpoint: string;
  global: boolean;
  integration?: string;
  /** Names and prefixes only: a value is never returned. */
  auth_headers?: { name: string; prefix: string }[];
  headers?: McpHeader[];
  reintrospect_interval_seconds?: number;
}

export interface OAuthClientItem extends ItemMeta {
  name: string;
  client_id: string;
  client_name: string;
  redirect_uris: string[];
}

/** The answer of POST /v1/mcp/servers/test. */
export type McpTestResult =
  | { ok: true; tools: { name: string; description?: string }[]; truncated?: boolean }
  | { ok: false; reason: string };

/** Whether an item can be changed here: a file's, and a part of an integration, cannot. */
export function isEditableItem(item: ItemMeta | undefined): item is ItemMeta & { version: number } {
  return item?.managed_by === 'console' && item.version !== undefined;
}
