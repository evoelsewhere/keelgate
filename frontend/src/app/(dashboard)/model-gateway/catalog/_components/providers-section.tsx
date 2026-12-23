'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */

import { useMemo, useState } from 'react';
import { Alert, Button, CodeBlock, EmptyState, Icon, Stack, Text } from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import {
  LocalTime,
  RecordCard,
  SmartTable,
  useIsDesktop,
  Branded,
  BrandMark,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import type { ProviderStatusWire } from '../../_services/catalog-server';
import { NarrowRecordList } from '../../_components/narrow-record-list';
import { StatusLabel } from '../../_components/status-label';
import { useWideLayout } from '../../_components/use-wide-layout';
import { useHasScope } from '../../../_components/permissions-provider';
import {
  credentialWords,
  isConsoleProvider,
  providerNames,
  providerStatus,
} from '../_utils/providers';
import { AddProviderDialog } from './providers/add-provider-dialog';
import type { OfferModelsActions } from './providers/offer-models-step';
import { ProviderDetailDialog } from './providers/provider-detail-dialog';

interface ProvidersSectionProps {
  providers: ProviderStatusWire[];
  error?: string | null;
  /** False when providers on this platform come from files only. */
  apiAuthoring?: boolean;
  /** The add dialog, when the page header opens it too. */
  adding?: boolean;
  onAddingChange?: (adding: boolean) => void;
  onChanged?: () => Promise<void> | void;
  onModelCreated?: OfferModelsActions['onModelCreated'];
  onOpenVirtualModel?: OfferModelsActions['onOpenVirtualModel'];
}

const EXAMPLE = `apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: InferenceProvider
metadata:
  name: openrouter
spec:
  type: compatible
  compatible:
    baseURL: https://openrouter.ai/api/v1
    apis: [chatCompletions, responses, messages]
    apiKeySecretRef:
      name: openrouter
      key: apiKey`;

function providerMatchesSearch(p: ProviderStatusWire, q: string): boolean {
  const { name, detail } = providerNames(p);
  return [p.name, name, detail, p.location].some((text) => text?.toLowerCase().includes(q));
}

function openLabel(p: ProviderStatusWire): string {
  const { name, detail } = providerNames(p);
  return `Open provider ${detail ? `${name}, ${detail}` : name}`;
}

function ProviderName({ provider }: { provider: ProviderStatusWire }) {
  const { name, detail } = providerNames(provider);
  return (
    <Branded name={provider.name} size="sm" fallback="server">
      <Stack gap="none" minWidth="none">
        <Text size="supporting" weight="emphasis" truncate title={name}>
          {name}
        </Text>
        {detail && (
          <Text size="caption" color="muted" truncate title={detail}>
            {detail}
          </Text>
        )}
      </Stack>
    </Branded>
  );
}

export function ProvidersSection({
  providers,
  error,
  apiAuthoring = false,
  adding,
  onAddingChange,
  onChanged = () => {},
  onModelCreated = () => {},
  onOpenVirtualModel = () => {},
}: ProvidersSectionProps) {
  const { productName } = useBrand();
  const wide = useWideLayout();
  const isDesktop = useIsDesktop();
  const canWrite = useHasScope('platform:catalog:write');
  const canChange = canWrite && apiAuthoring;
  const [addingHere, setAddingHere] = useState(false);
  const addOpen = adding ?? addingHere;
  const setAddOpen = onAddingChange ?? setAddingHere;
  const [selectedName, setSelectedName] = useState<string | null>(null);
  const selected = providers.find((p) => p.name === selectedName);
  const columns = useMemo<DataTableColumn<ProviderStatusWire>[]>(
    () => [
      {
        id: 'name',
        header: 'Provider',
        sortable: true,
        sortAccessor: (p) => providerNames(p).name.toLowerCase(),
        gridWidth: 'minmax(0, 1.4fr)',
        minWidth: '12rem',
        cell: (p) => <ProviderName provider={p} />,
      },
      {
        id: 'status',
        header: 'Status',
        sortable: true,
        sortAccessor: (p) => p.status,
        wrap: true,
        gridWidth: '9.5rem',
        minWidth: '8rem',
        cell: (p) => (
          // align="start" keeps the badge its natural width; a stretched badge fills the column.
          <Stack gap="tight" align="start">
            <StatusLabel status={providerStatus(p.status).dot}>
              {providerStatus(p.status).label}
            </StatusLabel>
            {p.error && (
              <Text size="caption" color="muted">
                {p.error}
              </Text>
            )}
          </Stack>
        ),
      },
      {
        id: 'location',
        header: 'Region or endpoint',
        gridWidth: 'minmax(0, 2.4fr)',
        minWidth: '10rem',
        cell: (p) => (
          <Text size="supporting" color="muted" mono>
            {p.location || '—'}
          </Text>
        ),
      },
      {
        id: 'credentials',
        header: 'Credentials',
        gridWidth: '9.5rem',
        minWidth: '9.5rem',
        cell: (p) => (
          <Stack gap="tight">
            <Text size="supporting">{credentialWords(p)}</Text>
            {p.assume_role_arn && (
              <Text size="caption" color="muted" mono>
                assumes {p.assume_role_arn}
              </Text>
            )}
          </Stack>
        ),
      },
      {
        id: 'managed',
        header: 'Managed',
        gridWidth: 'minmax(0, 1.6fr)',
        minWidth: '11rem',
        cell: (p) =>
          isConsoleProvider(p) ? (
            <Text size="supporting">In the console</Text>
          ) : (
            <Stack gap="tight">
              <Text size="supporting">Managed in files</Text>
              <Text size="caption" color="muted" mono>
                InferenceProvider/{p.resource}
              </Text>
            </Stack>
          ),
      },
      {
        id: 'models',
        header: 'Models',
        align: 'right',
        sortable: true,
        sortAccessor: (p) => p.model_count,
        gridWidth: '5rem',
        cell: (p) => (
          <Text mono tabular size="supporting">
            {String(p.model_count)}
          </Text>
        ),
      },
      {
        id: 'discovered',
        header: 'Last discovery',
        defaultVisible: false,
        gridWidth: '9rem',
        cell: (p) => (
          <Text size="supporting" color="muted">
            {p.last_discovered_at ? <LocalTime at={p.last_discovered_at} /> : '—'}
          </Text>
        ),
      },
    ],
    [],
  );

  if (error) {
    return (
      <Alert variant="error">
        <Icon name="alert-circle" size="2xs" color="status-error" />
        <Text size="caption" color="muted">
          Failed to load providers: {error}
        </Text>
      </Alert>
    );
  }

  const addButton = canChange ? (
    <Button size={isDesktop ? 'sm' : 'lg'} onClick={() => setAddOpen(true)}>
      <Icon name="plus" size="2xs" />
      Add provider
    </Button>
  ) : undefined;

  const dialogs = (
    <>
      {addOpen && canChange && (
        <AddProviderDialog
          onClose={() => setAddOpen(false)}
          onCreated={() => void onChanged()}
          onModelCreated={onModelCreated}
          onOpenVirtualModel={onOpenVirtualModel}
        />
      )}
      {selected && (
        <ProviderDetailDialog
          provider={selected}
          canChange={canChange}
          onClose={() => setSelectedName(null)}
          onChanged={onChanged}
          onModelCreated={onModelCreated}
          onOpenVirtualModel={onOpenVirtualModel}
        />
      )}
    </>
  );

  const empty = (
    <Stack gap="comfortable">
      <EmptyState
        icon="network"
        title="No providers yet"
        description="A provider gives agents and people models to use."
        {...(addButton && { action: addButton })}
      />
      <Stack gap="snug">
        <Text size="supporting" color="muted">
          {addButton ? 'Or declare' : 'Declare'} an InferenceProvider resource with its API key in a
          Secret, then run {productName}&apos;s config apply.
        </Text>
        <CodeBlock text={EXAMPLE} filename="openrouter.yaml" />
      </Stack>
    </Stack>
  );

  const list = (
    <Stack gap="snug">
      <Text size="supporting" color="muted">
        {apiAuthoring ? '' : 'Providers on this platform are managed in files. '}API keys stay in
        the gateway and are never shown here.
      </Text>
      {wide ? (
        <SmartTable
          tableId="catalogRegisteredProviders"
          data={providers}
          columns={columns}
          getRowKey={(p) => p.name}
          noun="providers"
          searchPlaceholder="Search providers…"
          searchFn={providerMatchesSearch}
          defaultSortId="name"
          defaultSortDir="asc"
          emptyMessage="No providers registered."
          filteredEmptyMessage="No providers match your search."
          onRowClick={(p) => setSelectedName(p.name)}
          rowLabel={openLabel}
        />
      ) : (
        <NarrowRecordList
          items={providers}
          getKey={(p) => p.name}
          noun="providers"
          searchPlaceholder="Search providers…"
          searchFn={providerMatchesSearch}
          emptyMessage="No providers registered."
          filteredEmptyMessage="No providers match your search."
          renderCard={(p) => (
            <RecordCard
              title={providerNames(p).name}
              leading={<BrandMark name={p.name} fallback="server" />}
              subtitle={providerNames(p).detail}
              label={openLabel(p)}
              onClick={() => setSelectedName(p.name)}
              trailing={
                <StatusLabel status={providerStatus(p.status).dot} size="caption">
                  {providerStatus(p.status).label}
                </StatusLabel>
              }
              fields={[
                { label: 'Models', value: String(p.model_count) },
                {
                  label: 'Managed',
                  value: isConsoleProvider(p) ? 'In the console' : 'Managed in files',
                },
                ...(p.location ? [{ label: 'Region or endpoint', value: p.location }] : []),
              ]}
              footer={
                p.error ? (
                  <Text size="caption" color="muted">
                    {p.error}
                  </Text>
                ) : undefined
              }
            />
          )}
        />
      )}
    </Stack>
  );

  // The dialogs stay at one place in the tree, so the first provider does not remount the one
  // that added it.
  return (
    <Stack>
      {providers.length === 0 ? empty : list}
      {dialogs}
    </Stack>
  );
}
