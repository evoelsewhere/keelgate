import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { ALL_NAV_SCOPES, dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockHandler } from '@keelgate/storybook/mock-api';
import { PlatformSettingsPage } from './platform-settings-page';
import {
  CHANGED_SETTINGS,
  NO_PAUSE,
  PAUSED,
  PALE_THEME,
  THEME_DOCUMENT,
  WRONG_THEME,
  fromFile,
  view,
  withTheme,
} from './platform-settings-mock-data';
import { readTheme } from './theme-document';
import { PHONE } from '@keelgate/components/story-viewports';
import {
  MOCK_SIZE_REPORT,
  MOCK_SOFTWARE,
} from '../../../environments/_components/software-mock-data';

const SERVER = {
  'GET /api/environment-sizes': { data: MOCK_SIZE_REPORT },
  'GET /api/environment-software': { data: MOCK_SOFTWARE },
};

const IN_USE = readTheme(THEME_DOCUMENT);

const REFUSED = {
  code: 'invalid_field',
  message: 'invalid value: the SVG has a <script> element, which a logo may not have',
};

const withSettings = (answer: MockHandler, pause: MockHandler = { data: NO_PAUSE }) =>
  dashboardPage({
    ...SERVER,
    'GET /api/platform-settings': answer,
    'GET /api/run-pause': pause,
    'PUT /api/platform-settings/:key': { data: {} },
    'DELETE /api/platform-settings/:key': { data: {} },
    'POST /api/platform-settings/theme-assets': () =>
      new Response(JSON.stringify(REFUSED), { status: 400 }),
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

/** New runs are paused: the card and the line on top say why, until when and what is still at work. */
export const Paused: Story = { decorators: [withSettings({ data: view() }, { data: PAUSED })] };

/** A name set in a file of the bundle, and a mounted theme file. */
export const FromFiles: Story = {
  args: { themeInUse: IN_USE },
  decorators: [withSettings({ data: view(fromFile('product_name'), { theme_file: true }) })],
};

/** A palette was chosen and not saved: the preview has it, the console does not. */
export const PaletteChosen: Story = {
  decorators: [withSettings({ data: view() })],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: 'Violet' }));
  },
};

/** A brand colour that does not read on light, with the way to fix it. */
export const HardToRead: Story = {
  decorators: [withSettings({ data: view(withTheme(PALE_THEME)) })],
};

/** Every colour of both modes, for a person who wants to set one alone. */
export const EachColour: Story = {
  decorators: [withSettings({ data: view(CHANGED_SETTINGS) })],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: 'Adjust each colour' }));
  },
};

/** A saved theme that a release stopped accepting: each fault stands where it belongs. */
export const ThemeWithFaults: Story = {
  decorators: [
    withSettings({
      data: view(withTheme(WRONG_THEME), {
        theme_errors: [{ path: 'fonts', message: 'unknown top-level key' }],
      }),
    }),
  ],
};

export const LogoRefused: Story = {
  decorators: [withSettings({ data: view(CHANGED_SETTINGS) })],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const file = new File(['<svg/>'], 'logo.svg', { type: 'image/svg+xml' });
    await userEvent.upload(await canvas.findByLabelText('Logo, SVG file'), file);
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

/** Turning on the deletion of old runs' messages: the dialog says which runs lose them, and that it is for good. */
export const DeleteOldRunRecords: Story = {
  decorators: [withSettings({ data: view() })],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const card = within(
      await canvas.findByRole('region', { name: 'Messages and events of old runs' }),
    );
    await userEvent.click(card.getByRole('checkbox'));
    await userEvent.click(card.getByRole('button', { name: 'Save' }));
  },
};

const DAY = 24 * 60 * 60 * 1000;
const backupMade = (ago: number) =>
  withSettings(() =>
    Response.json({
      data: view(CHANGED_SETTINGS, {
        last_backup: { at: new Date(Date.now() - ago).toISOString() },
      }),
    }),
  );

/** `make backup` ran on the host this night. */
export const BackupMade: Story = { decorators: [backupMade(DAY / 4)] };

/** Backups were made, and no more for some days. */
export const BackupOld: Story = { decorators: [backupMade(4 * DAY)] };

export const NotThePlatformOrganization: Story = {
  args: { themeInUse: IN_USE },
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
