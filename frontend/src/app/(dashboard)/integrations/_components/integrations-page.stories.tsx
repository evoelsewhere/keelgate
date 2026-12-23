import type { Meta, StoryObj } from '@storybook/react';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { MockHandler } from '@keelgate/storybook/mock-api';
import { IntegrationsPage } from './integrations-page';
import { DEFAULT_INTEGRATIONS, MANY_INTEGRATIONS, failure, listOf } from './integrations-mock-data';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/** The dashboard around the list, with the BFF answering the integrations list with `answer`. */
const withList = (answer: MockHandler) => dashboardPage({ 'GET /api/integrations': answer });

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

export const Loading: Story = { decorators: [withList(() => new Promise<Response>(() => {}))] };

export const LoadError: Story = { decorators: [withList(() => failure(503))] };

/** At a phone's width (360 px): cards, stacked sections, full-width controls. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px): the narrowest width with the sidebar rail and tables. */
export const Tablet: Story = { ...TABLET };
