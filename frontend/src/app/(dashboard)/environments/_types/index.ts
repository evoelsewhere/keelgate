// ── Display-layer types for the Environments feature ──────────────────────────
//
// EnvironmentRow is the shape consumed by the UI. The raw API shape
// (Environment) only appears at the service-layer boundary.

import { isDeclared } from '@keelgate/lib/declarative';
import type {
  Connector,
  Environment,
  EnvironmentFit,
  EnvironmentSize,
  EnvironmentUsage,
  EnvironmentVariable,
  SoftwareSelection,
} from '@keelgate/shared/api';

export type { Connector };

export interface EnvironmentRow {
  id: string;
  /** What agents select the environment by. */
  slug: string;
  /** The environment's name for people. */
  name: string;
  description: string;
  /** SandboxImage name. */
  sandboxImage: string;
  size: EnvironmentSize;
  egressHosts: string[];
  connectors: Connector[];
  software?: SoftwareSelection[];
  variables?: EnvironmentVariable[];
  setupScript?: string;
  /** Whether the server can run it, and why not. */
  fit?: EnvironmentFit;
  /** What an agent is told about the software. */
  agentGuide?: string;
  /** Choices whose version the catalogue no longer has. */
  outdatedSoftware?: NonNullable<Environment['outdated_software']>;
  /** What recent runs used; absent until enough of them were measured. */
  usage?: EnvironmentUsage | undefined;
  createdAt: string;
  updatedAt: string;
  /** Declared in the configuration repository: read-only here. */
  declared: boolean;
  /** The repository that drives a declared item, if its resource names one. */
  repository?: string;
}

// ── Transformers ──────────────────────────────────────────────────────────────

export function toEnvironmentRow(e: Environment): EnvironmentRow {
  return {
    id: e.id,
    // A keelgate-agents from the previous release sends only name, which is then the slug.
    slug: e.slug || e.name,
    name: e.name,
    description: e.description,
    sandboxImage: e.sandbox_image,
    size: e.size,
    egressHosts: e.egress_hosts ?? [],
    connectors: e.connectors ?? [],
    software: e.software ?? [],
    variables: e.variables ?? [],
    setupScript: e.setup_script ?? '',
    fit: e.fit,
    agentGuide: e.agent_guide ?? '',
    outdatedSoftware: e.outdated_software ?? [],
    usage: e.usage,
    createdAt: e.created_at,
    updatedAt: e.updated_at,
    declared: isDeclared(e),
    repository: e.repository,
  };
}

// ── Curated host lists ────────────────────────────────────────────────────────

/**
 * Common public package registries an agent typically needs to fetch
 * dependencies (npm, PyPI, Go modules, Rust crates, Debian apt). Surfaced as a
 * one-click "quick add" in the egress-hosts editor.
 */
export const COMMON_PACKAGE_REGISTRIES: readonly string[] = [
  'registry.npmjs.org',
  'pypi.org',
  'files.pythonhosted.org',
  'proxy.golang.org',
  'sum.golang.org',
  'index.crates.io',
  'static.crates.io',
  'deb.debian.org',
];
