import type { Meta, StoryObj } from '@storybook/react';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { DeliveryGrid } from './delivery-grid';
import { DeliveryDetailPanel } from './delivery-detail-panel';
import {
  DELIVERIES,
  FAILED_DELIVERY,
  OVER_FACTORY_LIMIT_DELIVERY,
  OVER_LIMIT_DELIVERY,
  SOURCES,
  SWALLOWED_REPEAT,
} from './triggers-mock-data';
import type { DeliveryRow } from '../_types';

const sourceName = (id: string) => SOURCES.find((s) => s.id === id)?.name ?? id;

/**
 * What arrived, and what came of it: a table where its columns fit, rows in one card below. A
 * delivery opens on its status and reason, then its facts and payload.
 */
const meta: Meta<typeof DeliveryGrid> = {
  title: 'Pages/Triggers/Deliveries',
  component: DeliveryGrid,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/triggers' } },
  },
  args: {
    deliveries: DELIVERIES,
    sourceName,
    onOpen: () => {},
    emptyMessage: 'No deliveries in the last 24 hours.',
    runHref: (d) => (d.runId === null ? undefined : `/agents/coder/runs/${d.runId}`),
  },
  decorators: [dashboardPage()],
};
export default meta;
type Story = StoryObj<typeof DeliveryGrid>;

const quiet = { loading: false, loadingMore: false, hasMore: false, error: null, loadOlder() {} };

export const Default: Story = {};

export const Empty: Story = { args: { deliveries: [] } };

export const Loading: Story = { args: { deliveries: [], paging: { ...quiet, loading: true } } };

export const LoadError: Story = {
  args: {
    deliveries: [],
    paging: { ...quiet, error: 'The triggers service is not reachable.', retry() {} },
  },
};

export const FilteredToNothing: Story = {
  args: {
    deliveries: [],
    emptyMessage: 'No failed deliveries in the last 24 hours.',
    filtered: true,
    onClearFilters: () => {},
  },
};

export const Phone: Story = { ...PHONE, parameters: { ...meta.parameters, ...PHONE.parameters } };

export const Tablet: Story = {
  ...TABLET,
  parameters: { ...meta.parameters, ...TABLET.parameters },
};

const dialog = (delivery: DeliveryRow): Story => ({
  render: () => (
    <DeliveryDetailPanel
      delivery={delivery}
      onClose={() => {}}
      sourceName={sourceName}
      onOpenTrigger={() => {}}
      onRedeliver={async () => ({ deliveryId: null, error: null })}
    />
  ),
});

export const FailedDialog: Story = dialog(FAILED_DELIVERY);

/** The ticket limit held it back: no failure, with what a person can do. */
export const OverTicketLimitDialog: Story = dialog(OVER_LIMIT_DELIVERY);

export const OverFactoryLimitDialog: Story = dialog(OVER_FACTORY_LIMIT_DELIVERY);

export const StartedDialog: Story = dialog(
  DELIVERIES.find((d) => d.status === 'dispatched') ?? FAILED_DELIVERY,
);

export const SkippedDialog: Story = dialog(
  DELIVERIES.find((d) => d.status === 'skipped') ?? FAILED_DELIVERY,
);

/** A repeat that kept the event it swallowed: nothing ran, so it can be replayed. */
export const SwallowedRepeatDialog: Story = dialog(SWALLOWED_REPEAT);
