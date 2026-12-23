import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { ALL_NAV_SCOPES, dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockHandler } from '@keelgate/storybook/mock-api';
import { PlatformSettingsPage } from './platform-settings-page';
import { CHANGED_SETTINGS, fromFile, view } from './platform-settings-mock-data';
import { PHONE } from '@keelgate/components/story-viewports';
import {
  MOCK_SIZE_REPORT,
  MOCK_SOFTWARE,
} from '../../../environments/_components/software-mock-data';

const SERVER = {
  'GET /api/environment-sizes': { data: MOCK_SIZE_REPORT },
  'GET /api/environment-software': { data: MOCK_SOFTWARE },
};

const withSettings = (answer: MockHandler) =>
  dashboardPage({
    ...SERVER,
    'GET /api/platform-settings': answer,
    'POST /api/platform-settings/theme-check': {
      data: {
        ok: false,
        errors: [{ path: 'keelgateVersion', message: 'required: the release of the theme' }],
      },
    },
  });

/** The settings of the install, one card each. */
const meta: Meta<typeof PlatformSettingsPage> = {
  title: 'Pages/Settings/Platform',
  component: PlatformSettingsPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/settings/platform' } },
  },
};

export default meta;
type Story = StoryObj<typeof PlatformSettingsPage>;

export const Default: Story = { decorators: [withSettings({ data: view() })] };

export const Changed: Story = {
  decorators: [withSettings({ data: view(CHANGED_SETTINGS) })],
};

/** A name set in a file of the bundle, and a mounted theme file. */
export const FromFiles: Story = {
  decorators: [withSettings({ data: view(fromFile('product_name'), { theme_file: true }) })],
};

export const BrokenTheme: Story = {
  decorators: [
    withSettings({
      data: view(CHANGED_SETTINGS, {
        theme_errors: [
          { path: 'tokens.--hades-raw-accent-400.dark', message: '"teal" is not a valid value' },
        ],
      }),
    }),
  ],
};

export const ThemeWithErrors: Story = {
  decorators: [withSettings({ data: view(CHANGED_SETTINGS) })],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: 'Check and preview' }));
  },
};

export const ShorterRetention: Story = {
  decorators: [withSettings({ data: view(CHANGED_SETTINGS) })],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const days = await canvas.findByRole('spinbutton', { name: 'Days' });
    await userEvent.clear(days);
    await userEvent.type(days, '7');
    await userEvent.click(canvas.getByRole('button', { name: 'Save days' }));
  },
};

export const NotThePlatformOrganization: Story = {
  decorators: [
    withSettings(
      () =>
        new Response(JSON.stringify({ code: 'not_platform_tenant', message: 'refused' }), {
          status: 403,
        }),
    ),
  ],
};

export const ReadOnly: Story = {
  decorators: [
    dashboardPage({
      ...sessionRoutes(ALL_NAV_SCOPES.filter((s) => s !== 'platform:write')),
      ...SERVER,
      'GET /api/platform-settings': { data: view(CHANGED_SETTINGS) },
    }),
  ],
};

export const Phone: Story = { ...Changed, globals: PHONE };
