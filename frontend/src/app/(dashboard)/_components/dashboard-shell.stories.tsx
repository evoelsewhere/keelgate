import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { Heading, Stack, Text } from '@keelgate/hades';
import { dashboardPage, MOCK_USER } from '@keelgate/storybook/dashboard-frame';
import { WAITING_OWNERS, waitingOf } from '../memory/_components/memory-mock-data';
import { mergeWithDefaults } from '../_preferences/preferences.schema';

/**
 * The dashboard shell: the sidebar with its places and the agents at work, the top bar with the
 * pages of a place, and the drawer. The session and the runs come from the mock API, as on the real
 * page.
 *
 * - From 1024 px the sidebar is full width. It can be folded to its icon rail.
 * - From 768 px to 1024 px it is the icon rail, with tooltips.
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
        laptop: { name: 'Laptop 1366', styles: { width: '1366px', height: '750px' } },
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

/** The search, the places, the agents at work and the account. */
export const Desktop: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'desktop', isRotated: false } },
};

/** The viewer folded the sidebar. */
export const Folded: Story = {
  globals: { viewport: { value: 'desktop', isRotated: false } },
  decorators: [dashboardPage({}, undefined, mergeWithDefaults({ sidebar: { collapsed: true } }))],
};

/** A place with several pages: they are in the top bar, and the sidebar marks the place. */
export const PagesOfAPlace: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'desktop', isRotated: false } },
  parameters: { nextjs: { appDirectory: true, navigation: { pathname: '/policy/grants' } } },
};

/** Pages that share an address differ in the query. */
export const PageInTheQuery: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'desktop', isRotated: false } },
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/catalogs', query: { tab: 'bundles' } },
    },
  },
};

/** The search, open with something typed. */
export const JumpTo: Story = {
  decorators: [
    dashboardPage({
      'GET /api/agents/types': {
        data: [
          { id: 'at-1', slug: 'builder', name: 'Builder' },
          { id: 'at-2', slug: 'build-verifier', name: 'Build verifier' },
          { id: 'at-3', slug: 'scoper', name: 'Scoper' },
        ],
      },
      'GET /api/triggers': {
        data: { triggers: [{ id: 't-1', name: 'factory-build', enabled: false }], stats: null },
      },
    }),
  ],
  globals: { viewport: { value: 'desktop', isRotated: false } },
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    await userEvent.click((await page.findAllByRole('button', { name: /Jump to/ }))[0]!);
    await userEvent.type(await page.findByPlaceholderText(/Page, agent/), 'buil');
    await page.findByText('factory-build');
  },
};

/** What needs a person, from the figure in the top bar. */
export const NeedsYou: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'desktop', isRotated: false } },
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    await userEvent.click(await page.findByRole('button', { name: /wait.* for a reply/ }));
  },
};

/** Memory proposals wait for the viewer too: one line under the runs. */
export const NeedsYouWithProposals: Story = {
  ...NeedsYou,
  decorators: [dashboardPage({ 'GET /api/agents/memories/waiting': waitingOf(WAITING_OWNERS) })],
};

/** No run is open and none failed. */
export const Quiet: Story = {
  decorators: [
    dashboardPage({
      'GET /api/agents/runs': { data: [], next_cursor: null },
      'GET /api/agents/runs/stats': { data: null },
    }),
  ],
  globals: { viewport: { value: 'desktop', isRotated: false } },
};

/** The icon rail of a tablet, with tooltips; the pages stay in the top bar. */
export const Tablet: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'tablet', isRotated: false } },
  parameters: { nextjs: { appDirectory: true, navigation: { pathname: '/policy/grants' } } },
};

/** On a phone the pages are a row under the top bar. */
export const PhonePages: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'phone', isRotated: false } },
  parameters: { nextjs: { appDirectory: true, navigation: { pathname: '/policy/evaluate' } } },
};

/** The drawer of a phone. */
export const Phone: Story = {
  decorators: [dashboardPage()],
  globals: { viewport: { value: 'phone', isRotated: false } },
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

/** The policy service does not answer: the sidebar says so and offers to try again. */
export const PermissionsUnread: Story = {
  globals: { viewport: { value: 'desktop', isRotated: false } },
  decorators: [
    dashboardPage({
      'GET /api/auth/session': {
        user: MOCK_USER,
        permissions: { scopes: [], unread: true },
        expiresAt: Math.floor(Date.now() / 1000) + 3600,
      },
    }),
  ],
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
