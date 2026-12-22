import type { Meta, StoryObj } from '@storybook/react';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import CatalogLoading from '../catalog/loading';
import KeysLoading from '../keys/loading';
import LogsLoading from '../logs/loading';
import ModelsLoading from '../models/loading';
import OverviewLoading from '../overview/loading';

/**
 * The `loading.tsx` fallbacks of the Model Gateway pages, side by side with the pages they stand in
 * for: the same header, grid and breakpoints, so nothing moves when the data arrives.
 */
const meta: Meta = {
  title: 'Pages/Models/Loading',
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/overview' } },
  },
  decorators: [dashboardPage()],
};

export default meta;
type Story = StoryObj;

export const Overview: Story = { render: () => <OverviewLoading /> };
export const Models: Story = { render: () => <ModelsLoading /> };
export const Logs: Story = { render: () => <LogsLoading /> };
export const Catalog: Story = { render: () => <CatalogLoading /> };
export const Keys: Story = { render: () => <KeysLoading /> };
