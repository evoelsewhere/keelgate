'use client';

/** @tier 3 — agents-scoped motif: shared between the builder wizard and the detail Configuration tab. */

import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Button,
  Checkbox,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Separator,
  Stack,
  Text,
} from '@keelgate/hades';
import { OptionRow, rowPress } from '@keelgate/components';
import { ownedFirst } from '@keelgate/components/connection-cards';
import { useIntegrationSummaries } from '@keelgate/components/integration-mark';
import type { McpCatalogTool, McpServer } from '@keelgate/shared/api';

// ── Tree derivation ──────────────────────

interface ToolRow {
  name: string;
  scope: string;
  description: string;
}
interface DomainRow {
  domain: string;
  tools: ToolRow[];
}
interface ServerRow {
  slug: string;
  displayName: string;
  /** The Integration that owns the server. */
  integration?: string;
  /** When its tools were last read: "healthy", "stale" or "unknown". */
  status?: string;
  domains: DomainRow[];
  scopes: string[];
}

function buildTree(servers: McpServer[], catalog: McpCatalogTool[]): ServerRow[] {
  const bySlug = new Map<string, ServerRow>();
  for (const t of catalog) {
    let server = bySlug.get(t.server_slug);
    if (!server) {
      const known = servers.find((s) => s.name === t.server_slug);
      server = {
        slug: t.server_slug,
        displayName: known?.display_name ?? t.server_slug,
        ...(known?.integration && { integration: known.integration }),
        ...(known?.status && { status: known.status }),
        domains: [],
        scopes: [],
      };
      bySlug.set(t.server_slug, server);
    }
    server.scopes.push(t.scope);
    const dot = t.tool_name.indexOf('.');
    const domainName = dot >= 0 ? t.tool_name.slice(0, dot) : t.tool_name;
    let domain = server.domains.find((d) => d.domain === domainName);
    if (!domain) {
      domain = { domain: domainName, tools: [] };
      server.domains.push(domain);
    }
    domain.tools.push({ name: t.tool_name, scope: t.scope, description: t.description });
  }
  const rows = [...bySlug.values()];
  for (const s of rows) {
    s.domains.sort((a, b) => a.domain.localeCompare(b.domain));
    for (const d of s.domains) d.tools.sort((a, b) => a.name.localeCompare(b.name));
  }
  return ownedFirst(rows.sort((a, b) => a.slug.localeCompare(b.slug)));
}

const WRAP = { overflowWrap: 'anywhere' } as const;

const TWO_LINES = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
} as const;

/** A row a finger can hit, which shows that it can be pressed. */
const PRESSABLE = { minHeight: 44, cursor: 'pointer' } as const;

/** A tool's description in two lines; a longer one opens from a button, by key or touch. */
function Description({ name, text }: { name: string; text: string }) {
  const [open, setOpen] = useState(false);
  const [overflows, setOverflows] = useState(false);
  const box = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    const el = box.current;
    if (!el || open) return;
    // More than rounding and the room kept for the tails of letters; a hidden line is far taller.
    const measure = () => setOverflows(el.scrollHeight > el.clientHeight + 8);
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    return () => observer.disconnect();
  }, [text, open]);

  return (
    <Stack gap="tight" align="start" grow minWidth="none">
      <Text ref={box} size="caption" color="muted" {...(!open && { style: TWO_LINES })}>
        {text}
      </Text>
      {(overflows || open) && (
        <Button
          variant="ghost"
          size="xs"
          aria-expanded={open}
          aria-label={`${open ? 'Less' : 'More'} about ${name}`}
          onClick={() => setOpen((o) => !o)}
        >
          {open ? 'Less' : 'More'}
        </Button>
      )}
    </Stack>
  );
}

export function McpToolTree({
  servers,
  catalog,
  granted,
  onChange,
}: {
  servers: McpServer[];
  catalog: McpCatalogTool[];
  granted: string[];
  onChange: (scopes: string[]) => void;
}) {
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const integrations = useIntegrationSummaries();

  const tree = useMemo(() => buildTree(servers, catalog), [servers, catalog]);
  const grantedSet = useMemo(() => new Set(granted), [granted]);

  const toggleMany = (scopes: string[], on: boolean) => {
    const next = new Set(grantedSet);
    for (const s of scopes) {
      if (on) next.add(s);
      else next.delete(s);
    }
    onChange([...next].sort());
  };

  return (
    <Stack gap="snug">
      {tree.map((server) => {
        const grantedHere = server.scopes.filter((sc) => grantedSet.has(sc));
        const on = grantedHere.length > 0;
        const whole = on && grantedHere.length === server.scopes.length;
        const isOpen = !!expanded[server.slug];
        return (
          <Collapsible
            key={server.slug}
            open={isOpen}
            onOpenChange={(next) => setExpanded((e) => ({ ...e, [server.slug]: next }))}
          >
            <OptionRow
              title={server.displayName}
              detail={
                <Stack direction="horizontal" gap="snug" wrap>
                  <Text as="span" size="caption" mono color="muted">
                    mcp:{server.slug}:use
                  </Text>
                  {server.integration && (
                    <Text as="span" size="caption" color="muted">
                      {`from ${integrations.get(server.integration)?.displayName ?? server.integration}`}
                    </Text>
                  )}
                </Stack>
              }
              meta={
                on
                  ? whole
                    ? `All ${server.scopes.length} tools`
                    : `${grantedHere.length} of ${server.scopes.length} tools`
                  : undefined
              }
              // The status says when the tools were last read, not whether the server answers.
              unavailable={server.status === 'stale' ? 'Not synced recently' : undefined}
              selected={on}
              onSelect={() => toggleMany(server.scopes, !whole)}
              control={
                <Checkbox
                  size="md"
                  checked={whole}
                  indeterminate={on && !whole}
                  onChange={(checked) => toggleMany(server.scopes, checked)}
                  aria-label={`Grant all ${server.displayName} tools`}
                />
              }
              trailing={
                <CollapsibleTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={`${isOpen ? 'Collapse' : 'Expand'} ${server.displayName} tools`}
                  >
                    <Icon name="chevron-down" rotate={isOpen ? 180 : 0} />
                  </Button>
                </CollapsibleTrigger>
              }
            >
              <CollapsibleContent>
                <Separator />
                <Stack direction="horizontal" align="center" gap="snug" padding="cozy">
                  <Text as="span" size="micro" color="subtle">
                    Choose the tools this agent may call
                  </Text>
                  <Stack grow />
                  <Button
                    variant="outline-muted"
                    size="xs"
                    onClick={() => toggleMany(server.scopes, true)}
                  >
                    Select all
                  </Button>
                  <Button
                    variant="outline-muted"
                    size="xs"
                    onClick={() => toggleMany(server.scopes, false)}
                  >
                    Clear
                  </Button>
                </Stack>

                {server.domains.map((domain) => {
                  const domainScopes = domain.tools.map((t) => t.scope);
                  const domainGranted = domainScopes.filter((sc) => grantedSet.has(sc));
                  const domainAll = domainGranted.length === domainScopes.length;
                  const domainSome = domainGranted.length > 0 && !domainAll;
                  return (
                    <Stack key={domain.domain} gap="none">
                      <Separator />
                      <Stack
                        direction="horizontal"
                        align="center"
                        gap="cozy"
                        padding="cozy"
                        onClick={rowPress(() => toggleMany(domainScopes, !domainAll))}
                        style={PRESSABLE}
                      >
                        <Checkbox
                          checked={domainAll}
                          indeterminate={domainSome}
                          onChange={(checked) => toggleMany(domainScopes, checked)}
                          aria-label={`Grant all ${domain.domain} tools`}
                        />
                        <Stack
                          direction="horizontal"
                          align="center"
                          gap="snug"
                          wrap
                          grow
                          minWidth="none"
                        >
                          <Text as="span" size="caption" weight="heavy">
                            {domain.domain}
                          </Text>
                          <Text as="span" size="micro" mono color="subtle" style={WRAP}>
                            mcp:{server.slug}:{domain.domain}:use
                          </Text>
                        </Stack>
                        <Text as="span" size="micro" color="subtle" tabular>
                          {domainGranted.length} of {domainScopes.length}
                        </Text>
                      </Stack>
                      {domain.tools.map((tool) => {
                        const toolOn = grantedSet.has(tool.scope);
                        return (
                          <Stack key={tool.scope} gap="none">
                            <Separator />
                            <Stack
                              direction="horizontal"
                              align="start"
                              gap="cozy"
                              padding="cozy"
                              paddingInline="relaxed"
                              onClick={rowPress(() => toggleMany([tool.scope], !toolOn))}
                              style={PRESSABLE}
                            >
                              <Checkbox
                                checked={toolOn}
                                onChange={(checked) => toggleMany([tool.scope], checked)}
                                aria-label={`Grant ${tool.name}`}
                              />
                              {/* On a phone the description goes under the name, at full width. */}
                              <Stack
                                direction={{ base: 'vertical', md: 'horizontal' }}
                                gap="snug"
                                grow
                                minWidth="none"
                              >
                                <Stack
                                  gap="tight"
                                  minWidth={{ base: 'none', md: 'form-field' }}
                                  maxWidth={{ base: 'full', md: 'form-field' }}
                                  shrink={false}
                                >
                                  <Text as="span" size="caption" mono weight="heavy" style={WRAP}>
                                    {tool.name}
                                  </Text>
                                  <Text as="span" size="micro" mono color="subtle" style={WRAP}>
                                    {tool.scope}
                                  </Text>
                                </Stack>
                                {tool.description && (
                                  <Description name={tool.name} text={tool.description} />
                                )}
                              </Stack>
                            </Stack>
                          </Stack>
                        );
                      })}
                    </Stack>
                  );
                })}
              </CollapsibleContent>
            </OptionRow>
          </Collapsible>
        );
      })}
    </Stack>
  );
}
