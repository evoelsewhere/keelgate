import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { MockHandler } from '@keelgate/storybook/mock-api';
import { IntegrationsPage } from './integrations-page';
import {
  CONNECTING_GITHUB,
  CONSOLE_GITHUB,
  DEFAULT_INTEGRATIONS,
  MANY_INTEGRATIONS,
  SETUPS,
  failure,
  formSetup,
  listOf,
} from './integrations-mock-data';
import type { FormProvider } from '@keelgate/shared/api';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/** The dashboard around the list, with the BFF answering the integrations list with `answer`. */
const withList = (answer: MockHandler, setups: typeof SETUPS = []) =>
  dashboardPage({
    'GET /api/integrations': answer,
    'GET /api/integrations/setups': { data: { setups } },
  });

/**
 * The tenant's integrations with the ones that need action first: a table from a tablet width up,
 * a card each below it.
 */
const meta: Meta<typeof IntegrationsPage> = {
  title: 'Pages/Integrations/List',
  component: IntegrationsPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/integrations' } },
  },
};

export default meta;
type Story = StoryObj<typeof IntegrationsPage>;

export const Default: Story = { decorators: [withList({ data: listOf(DEFAULT_INTEGRATIONS) })] };

/** Twelve integrations with long names and every kind of fault. */
export const Many: Story = { decorators: [withList({ data: listOf(MANY_INTEGRATIONS) })] };

/** A reader without `identity:users:read`: no Linked figure. */
export const NoPeopleAccess: Story = {
  decorators: [withList({ data: listOf(DEFAULT_INTEGRATIONS, false) })],
};

export const Empty: Story = { decorators: [withList({ data: listOf([]) })] };

/** The tenant takes its integrations from files: no way to connect one here. */
export const ManagedInFilesOnly: Story = {
  decorators: [withList({ data: listOf([], true, false) })],
};

/** One integration created in the console that is not running yet, and one that is. */
export const Connecting: Story = {
  decorators: [withList({ data: listOf([CONNECTING_GITHUB, CONSOLE_GITHUB]) })],
};

/** A setup that waits for the installation and one that never reached GitHub. */
export const UnfinishedSetups: Story = {
  decorators: [withList({ data: listOf(DEFAULT_INTEGRATIONS) }, SETUPS)],
};

/** The first step of connecting GitHub, from the empty list. */
export const ConnectDialog: Story = {
  ...Empty,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: 'Connect' }));
    await userEvent.click(await canvas.findByRole('button', { name: 'Connect GitHub' }));
  },
};

export const ConnectDialogPhone: Story = { ...ConnectDialog, ...PHONE };

const press = async (canvasElement: HTMLElement, name: string) => {
  const canvas = within(canvasElement.ownerDocument.body);
  await userEvent.click(await canvas.findByRole('button', { name }));
};

/** Which system to connect. */
export const Chooser: Story = {
  ...Empty,
  play: ({ canvasElement }) => press(canvasElement, 'Connect'),
};

/** The form of one provider, continued from its unfinished setup. */
const form = (provider: FormProvider): Story => ({
  decorators: [withList({ data: listOf(DEFAULT_INTEGRATIONS) }, [formSetup(provider)])],
  play: ({ canvasElement }) => press(canvasElement, `Continue ${provider}-example`),
});

export const SlackForm: Story = form('slack');
export const GitLabForm: Story = form('gitlab');
export const PlaneForm: Story = form('plane');
export const AtlassianForm: Story = form('atlassian');
export const ServiceNowForm: Story = form('servicenow');

/** A refused token, at its field. */
export const RefusedToken: Story = {
  decorators: [
    dashboardPage({
      'GET /api/integrations': { data: listOf(DEFAULT_INTEGRATIONS) },
      'GET /api/integrations/setups': { data: { setups: [formSetup('gitlab')] } },
      'POST /api/integration-setups/:provider/:id/finish': () =>
        new Response(
          JSON.stringify({
            code: 'integration_check_failed',
            message: 'token: the token lacks a scope',
            details: { field: 'token', reason: 'missing_scope', scopes: ['read_api'] },
          }),
          { status: 400, headers: { 'Content-Type': 'application/json' } },
        ),
    }),
  ],
  play: async ({ canvasElement }) => {
    await press(canvasElement, 'Continue gitlab-example');
    const canvas = within(canvasElement.ownerDocument.body);
    await userEvent.type(await canvas.findByLabelText('Group path'), 'example-org/platform');
    await userEvent.type(canvas.getByLabelText('Service account token'), 'example-token');
    await userEvent.type(canvas.getByLabelText('Webhook signing token'), 'whsec_exampleexample');
    await userEvent.click(canvas.getByRole('button', { name: 'Connect' }));
  },
};

export const Loading: Story = { decorators: [withList(() => new Promise<Response>(() => {}))] };

export const LoadError: Story = { decorators: [withList(() => failure(503))] };

/** At a phone's width (360 px): cards, stacked sections, full-width controls. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px): the narrowest width with the sidebar rail and tables. */
export const Tablet: Story = { ...TABLET };
