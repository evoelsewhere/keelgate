import { Suspense } from 'react';
import { PermissionsProvider } from './_components';
import { DashboardShell } from './_components/dashboard-shell';
import { AgentBuilderRoot } from './agents/_components/builder/agent-builder-root';
import { PreferencesProvider } from './_preferences/preferences-context';
import { getPreferences } from './_preferences/preferences-server';
import { mergeWithDefaults } from './_preferences/preferences.schema';
import { getSession, isSessionValid } from '@keelgate/server/session';

/**
 * Dashboard shell layout — sidebar + header + scrollable main.
 *
 * Covers all routes under (dashboard)/: runs, agents, events, policy, model gateway and the rest.
 *
 * The viewer's saved preferences are read here, on the server, and handed to the shell: the
 * sidebar's order, folded groups and collapsed state are in the first HTML, so the first paint is
 * the arrangement the viewer left. `DashboardShell` draws the chrome as `PageLayout` slots:
 *   - from `lg` (1024 px) the sidebar is full width, or the icon rail when the viewer folded it;
 *   - from `md` (768 px) to `lg` it is the icon rail, with the drawer behind its menu button;
 *   - below `md` it is the drawer, opened by the hamburger in the header.
 *
 * `PageGutter` pads every page once (16px, fluid up to the page width); pages and feature layouts
 * set no outer padding of their own.
 *
 * `PermissionsProvider` fetches the principal's scope set from the BFF session
 * and provides it to all client components via React context (docs/adr/2026-04-14-frontend-policy-projection.md).
 */
export default async function DashboardLayout({ children }: { children: React.ReactNode }) {
  const session = await getSession();
  const initialPreferences = isSessionValid(session)
    ? await getPreferences(session.accessToken)
    : mergeWithDefaults({});

  return (
    <PermissionsProvider>
      <PreferencesProvider initialPreferences={initialPreferences}>
        <DashboardShell
          version={process.env.KEELGATE_VERSION}
          after={
            // The agent builder opens over any dashboard route via ?agent=
            // (docs/adr/2026-07-17-agent-builder.md §1). useSearchParams
            // requires the Suspense boundary.
            <Suspense fallback={null}>
              <AgentBuilderRoot />
            </Suspense>
          }
        >
          {children}
        </DashboardShell>
      </PreferencesProvider>
    </PermissionsProvider>
  );
}
