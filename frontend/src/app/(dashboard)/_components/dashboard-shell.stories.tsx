import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { Heading, Stack, Text } from '@keelgate/hades';
import { dashboardPage, MOCK_USER } from '@keelgate/storybook/dashboard-frame';
import { mergeWithDefaults } from '../_preferences/preferences.schema';

/**
 * The dashboard shell: the sidebar with its groups, items and child pages, the header, and the
 * drawer. The session and the run figures come from the mock API, as on the real page.
 *
 * - From 1024 px the sidebar is full width: labels, counts and the user footer. Only the group
 *   that holds the current page is open; the others show their label. It can be folded to its
 *   icon rail.
 * - From 768 px to 1024 px it is the icon rail: tooltips, and a flyout for items with children.
 * - Below 768 px it is the drawer, opened by the hamburger in the header.
 *
 * Use the viewport toolbar to see each width, or the stories below.
 *
 * Each story adds the shell itself: a decorator here and one on a story would draw it twice.
 */
const meta: Meta = {
  title: 'Pages/Dashboard/Shell',
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/runs' } },
    viewport: {
      options: {
        phone: { name: 'Phone 360', styles: { width: '360px', height: '740px' } },
        tablet: { name: 'Tablet 768', styles: { width: '768px', height: '1024px' } },
        desktop: { name: 'Desktop 1280', styles: { width: '1280px', height: '800px' } },
        laptop: { name: 'Laptop 1366', styles: { width: '1366px', height: '650px' } },
      },
    },
  },
  render: () => (
    <Stack gap="comfortable">
      <Heading variant="title">Runs</Heading>
      <Text color="muted">Page content sits in the one gutter every dashboard page shares.</Text>
    </Stack>
  ),
};
export default meta;
type Story = StoryObj;

/** Full labels, counts, the child pages of the active item, and the user footer. */
export const Desktop: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'desktop', isRotated: false } },
};

/** The viewer folded the sidebar. */
export const Folded: Story = {
  globals: { viewport: { value: 'desktop', isRotated: false } },
  decorators: [dashboardPage({}, undefined, mergeWithDefaults({ sidebar: { collapsed: true } }))],
};

/** What the viewer left: Platform open beside Control Plane, and Integrations open. */
export const SavedState: Story = {
  globals: { viewport: { value: 'desktop', isRotated: false } },
  parameters: { nextjs: { appDirectory: true, navigation: { pathname: '/integrations' } } },
  decorators: [
    dashboardPage(
      {},
      undefined,
      mergeWithDefaults({
        sidebar: {
          groupOpen: { platform: true },
          openBranches: ['integrations'],
        },
      }),
    ),
  ],
};

/** A page under a tab of an item: the tab is lit and its parent stays open. */
export const ActiveChild: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'desktop', isRotated: false } },
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/catalogs', query: { tab: 'bundles' } },
    },
  },
};

/** The icon rail of a tablet; the flyout opens beside it. */
export const Tablet: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'tablet', isRotated: false } },
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    await userEvent.click(await page.findByRole('button', { name: 'Integrations' }));
  },
};

/** The drawer of a phone, with the hamburger, the breadcrumb and the live figures in the header. */
export const Phone: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'phone', isRotated: false } },
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    await userEvent.click(await page.findByRole('button', { name: 'Open navigation' }));
  },
};

/** Every group and branch open on a phone: the drawer scrolls, with no scrollbar drawn. */
export const PhoneEverythingOpen: Story = {
  globals: { viewport: { value: 'phone', isRotated: false } },
  decorators: [
    dashboardPage(
      {},
      undefined,
      mergeWithDefaults({
        sidebar: {
          groupOpen: { 'control-plane': true, 'model-gateway': true, platform: true },
          openBranches: ['triggers', 'skills', 'integrations', 'policy'],
        },
      }),
    ),
  ],
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    await userEvent.click(await page.findByRole('button', { name: 'Open navigation' }));
  },
};

/** A laptop window: the default sidebar fits without a scrollbar. */
export const Laptop: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'laptop', isRotated: false } },
};

/** A detail page: the breadcrumb shows the section and the page. */
export const DetailPage: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'phone', isRotated: false } },
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/agents/pr-summariser-with-a-long-name' },
    },
  },
};

/** The session has not answered yet, so the sidebar is a placeholder in the saved shape. */
export const Loading: Story = {
  globals: { viewport: { value: 'desktop', isRotated: false } },
  decorators: [dashboardPage({ 'GET /api/auth/session': () => new Promise(() => {}) })],
};

/** Someone without any role: the sidebar says there are no pages to open. */
export const NoScopes: Story = {
  globals: { viewport: { value: 'desktop', isRotated: false } },
  decorators: [
    dashboardPage({
      'GET /api/auth/session': {
        user: MOCK_USER,
        permissions: { scopes: [] },
        expiresAt: Math.floor(Date.now() / 1000) + 3600,
      },
    }),
  ],
};
