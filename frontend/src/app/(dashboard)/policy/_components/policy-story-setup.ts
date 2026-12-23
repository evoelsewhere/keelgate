import { expect, userEvent, waitFor } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import PolicyLayout from '../overview/layout';
import { POLICY_WRITE_SCOPES } from './policy-mock-data';

/** Wraps a story in the dashboard chrome and the grants-read page guard, with write scopes so action buttons show. */
export const withPolicy = (routes: MockRoutes = {}) => [
  dashboardPage({ ...sessionRoutes(POLICY_WRITE_SCOPES), ...routes }, PolicyLayout),
];

/** The write buttons stay disabled until the session's scopes load, so wait before clicking. */
export async function clickWhenEnabled(find: () => HTMLElement) {
  await waitFor(() => expect(find()).toBeEnabled());
  await userEvent.click(find());
}

/** Storybook parameters shared by every policy page story. */
export const policyParameters = (pathname: string, query: Record<string, string> = {}) => ({
  layout: 'fullscreen' as const,
  nextjs: { appDirectory: true, navigation: { pathname, query } },
});
