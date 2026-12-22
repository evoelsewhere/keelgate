/** @tier 3 — mcp-gateway-scoped. A generated MCP client config (JSON or CLI commands) with copy. */
'use client';

import { CodeBlock } from '@keelgate/hades';

interface ConfigBlockProps {
  text: string;
  filename?: string;
  /** Render as shell commands (Claude Code) instead of JSON: wrapped, so a long URL never scrolls the page. */
  command?: boolean;
}

/**
 * The config is code, so it scrolls inside its own block (JSON) or wraps (commands); the page
 * around it never grows sideways. The copy button is the block's own.
 */
export function ConfigBlock({ text, filename, command = false }: ConfigBlockProps) {
  return (
    <CodeBlock
      key={text}
      text={text}
      wrap={command}
      {...(command ? {} : { language: 'json' as const })}
      {...(filename ? { filename } : {})}
    />
  );
}
