'use client';

/**
 * The dashboard chrome for page stories: sidebar, header and the providers the
 * real layout wraps every page in. It mirrors `app/(dashboard)/layout.tsx`
 * without the server-side session and preferences lookups.
 */

import * as React from 'react';
import type { Decorator } from '@storybook/react';
import { TooltipProvider } from '@keelgate/hades';
import { DashboardShell, PermissionsProvider } from '../app/(dashboard)/_components';
import { PreferencesProvider } from '../app/(dashboard)/_preferences/preferences-context';
import {
  PREFERENCE_DEFAULTS,
  type UserPreferences,
} from '../app/(dashboard)/_preferences/preferences.schema';
import type { RunState, RunWithAttribution } from '@keelgate/shared/api';
import { mockApi, type MockRequest, type MockRoutes } from './mock-api';

/**
 * Enough scopes to show every navigation entry and control. Two-part scopes
 * cover every scope of the same type and action.
 */
export const ALL_NAV_SCOPES = [
  'agents:read',
  'agents:write',
  'triggers:read',
  'triggers:write',
  'trigger:fire',
  'platform:read',
  'platform:write',
  'inference:list',
  'inference:use',
  'skills:read',
  'events:read',
];

/** Run stats with runs in flight and failures, so the shell shows what is live. */
export const MOCK_RUN_STATS = {
  total: 42,
  triggered: 30,
  completed: 36,
  failed: 2,
  durations: {
    median_ms: 90_000,
    p95_ms: 200_000,
    p99_ms: 210_000,
    longest_ms: 220_000,
    capped: false,
    buckets: [1, 0, 0, 2, 0, 0, 3, 1, 0, 1],
    overflow: 0,
  },
  current: {
    total: 12,
    by_state: { completed: 7, failed: 2, active: 3, idle: 1 },
    live: 3,
    live_by_agent_type: { 'at-1': 2, 'at-2': 1 },
    longest_live_ms: 60_000,
  },
};

const minutesAgo = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

function mockRun(
  id: string,
  state: RunState,
  agent: [slug: string, name: string],
  summary: string,
  minutes: number,
): RunWithAttribution {
  return {
    id,
    tenant_id: 'tenant-1',
    agent_type_id: `at-${agent[0]}`,
    agent_slug: agent[0],
    agent_name: agent[1],
    state,
    instance_id: '',
    created_by: 'usr_42b7e9',
    started_at: minutesAgo(minutes),
    completed_at: state === 'failed' ? minutesAgo(minutes - 1) : null,
    created_at: minutesAgo(minutes),
    updated_at: minutesAgo(minutes),
    summary,
  };
}

/** The runs the shell reads: at work, waiting for a person, and failed today. */
export const mockShellRuns = (): RunWithAttribution[] => [
  mockRun('r-1', 'active', ['builder', 'Builder'], 'Build issue 30', 11),
  mockRun('r-2', 'idle', ['scoper', 'Scoper'], 'Write the spec for issue 35', 4),
  mockRun('r-3', 'active', ['pr-summariser', 'PR summariser'], 'Summarise pull request 41', 2),
  mockRun('r-4', 'starting', ['watcher', 'Watcher'], 'Check the deploy', 1),
  mockRun('r-5', 'failed', ['qa', 'QA'], 'Try the import dialog on a phone', 95),
  mockRun('r-6', 'failed', ['builder', 'Builder'], 'Build issue 28', 240),
];

export const MOCK_USER = { sub: 'usr_42b7e9', email: 'dev@keelgate.example', name: 'Dev Operator' };

/** The session answer the permissions provider asks for on mount. */
export function sessionRoutes(scopes: string[] = ALL_NAV_SCOPES): MockRoutes {
  return {
    'GET /api/auth/session': {
      user: MOCK_USER,
      tenantId: 'tenant-1',
      tenants: [{ id: 'tenant-1', displayName: 'Acme Platform', active: true }],
      permissions: { scopes },
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
    },
    // The shell reads what is live from these two; a page story may mock them itself.
    'GET /api/agents/runs/stats': { data: MOCK_RUN_STATS },
    'GET /api/run-pause': { data: { paused: false } },
    'GET /api/agents/memories/waiting': { owners: [], total: 0, to_decide: 0 },
    'GET /api/agents/runs': ({ url }: MockRequest) => {
      const states = url.searchParams.get('state')?.split(',');
      const data = mockShellRuns().filter((run) => !states || states.includes(run.state));
      return { data, next_cursor: null };
    },
  };
}

/** A route layout, such as `policy/grants/layout.tsx`, that adds a scope guard. */
export type RouteLayout = React.ComponentType<{ children: React.ReactNode }>;

export function DashboardFrame({
  children,
  routeLayout: RouteLayout,
  preferences = PREFERENCE_DEFAULTS,
}: {
  children: React.ReactNode;
  routeLayout?: RouteLayout;
  /** What the viewer has saved: whether the sidebar is folded, and the rest. */
  preferences?: UserPreferences;
}) {
  return (
    <TooltipProvider>
      <PermissionsProvider>
        <PreferencesProvider initialPreferences={preferences}>
          <DashboardShell>
            {RouteLayout ? <RouteLayout>{children}</RouteLayout> : children}
          </DashboardShell>
        </PreferencesProvider>
      </PermissionsProvider>
    </TooltipProvider>
  );
}

/**
 * Story decorator: wraps the story in the dashboard chrome and answers the
 * session call plus whatever page routes the story passes in. Pass a route
 * layout only when it does more than pad, such as a scope guard.
 */
export function dashboardPage(
  routes: MockRoutes = {},
  routeLayout?: RouteLayout,
  preferences?: UserPreferences,
): Decorator {
  const withApi = mockApi({ ...sessionRoutes(), ...routes });
  const WithDashboard: Decorator = (Story, context) =>
    withApi(
      () => (
        <DashboardFrame
          {...(routeLayout ? { routeLayout } : {})}
          {...(preferences ? { preferences } : {})}
        >
          <Story />
        </DashboardFrame>
      ),
      context,
    );
  return WithDashboard;
}
