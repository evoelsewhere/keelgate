'use client';

/** @tier 3 — settings-scoped. The settings that hold for the whole install. */

import { useCallback, useEffect, useState } from 'react';
import { Alert, Button, EmptyState, Heading, Skeleton, Stack } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components/page-header';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { useHasScope, useTenantLocked } from '../../../_components/permissions-provider';
import type { PlatformSetting, PlatformSettingsView, SettingKey, ThemeValues } from '../_types';
import { fetchPlatformSettings, type Failure } from '../_services/settings-api';
import { LastBackup } from './last-backup';
import { ProductNameCard } from './product-name-setting';
import { RetentionCard } from './retention-setting';
import { RunPauseCard } from './run-pause-setting';
import { RunRecordCard } from './run-record-setting';
import { SettingRegion } from './setting-card';
import { SizesCard } from './sizes-setting';
import { SoftwareCard } from './software-setting';
import { ThemeCard, ThemeInUse } from './theme-setting';

function find<K extends SettingKey>(view: PlatformSettingsView, key: K) {
  return view.settings.find((s): s is Extract<PlatformSetting, { key: K }> => s.key === key);
}

function Loading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading settings" aria-busy="true">
      {Array.from({ length: 3 }, (_, i) => (
        <Skeleton key={i} shape="block" width="full" size="lg" />
      ))}
    </Stack>
  );
}

export function PlatformSettingsPage({
  defaultThemeShown = false,
  themeInUse = null,
}: {
  defaultThemeShown?: boolean;
  /** The theme the console is drawn with, for a person who cannot read the setting. */
  themeInUse?: ThemeValues | null;
}) {
  const [view, setView] = useState<PlatformSettingsView | null>(null);
  const [failure, setFailure] = useState<Failure | null>(null);
  const mayWrite = useHasScope('platform:settings:write');
  const locked = useTenantLocked();
  const editable = mayWrite && !locked;

  const [attempt, setAttempt] = useState(0);

  // A read after a change keeps the cards and what they say while it runs.
  useEffect(() => {
    let current = true;
    void fetchPlatformSettings().then((res) => {
      if (!current) return;
      if (res.ok) setView(res.data);
      setFailure(res.ok ? null : res);
    });
    return () => {
      current = false;
    };
  }, [attempt]);

  const reload = useCallback(() => setAttempt((n) => n + 1), []);

  let body;
  if (failure?.code === 'not_platform_tenant') {
    body = (
      <Stack gap="loose">
        <EmptyState
          icon="settings"
          title="Another organization manages the platform"
          description="These settings hold for every organization, so only the one that manages the platform can see and change them. With several organizations, set spec.managesPlatform: true in the KeelgateTenant file of one and apply it."
        />
        {themeInUse && (
          <SettingRegion title="Theme in use">
            <Heading variant="subsection" level={2}>
              Theme in use
            </Heading>
            <ThemeInUse values={themeInUse} />
          </SettingRegion>
        )}
      </Stack>
    );
  } else if (!view) {
    body = failure ? (
      <Stack gap="cozy" align="start">
        <Alert variant="error">
          {loadErrorMessage(failure.status, 'platform settings', failure.message)}
        </Alert>
        <Button variant="secondary" size="sm" onClick={reload}>
          Try again
        </Button>
      </Stack>
    ) : (
      <Loading />
    );
  } else {
    const name = find(view, 'product_name');
    const theme = find(view, 'theme');
    const retention = find(view, 'event_retention_days');
    const records = find(view, 'run_record_days');
    const sizes = find(view, 'environment_sizes');
    const disabled = find(view, 'disabled_software');
    const terms = find(view, 'accepted_terms');
    body = (
      // The room at the end lets the last buttons stand above the save bar.
      <Stack gap="none" style={{ paddingBottom: 56 }}>
        {failure && (
          <Alert variant="error">
            {loadErrorMessage(failure.status, 'platform settings', failure.message)}
          </Alert>
        )}
        {mayWrite && locked && (
          <Alert variant="info">This organization takes its changes from files.</Alert>
        )}
        {view.last_backup && (
          <Stack paddingBottom="relaxed">
            <LastBackup backup={view.last_backup} />
          </Stack>
        )}
        <RunPauseCard editable={mayWrite} />
        {name && (
          <ProductNameCard
            setting={name}
            editable={editable}
            themeFile={view.theme_file}
            onChanged={reload}
          />
        )}
        {theme && (
          <ThemeCard
            setting={theme}
            productName={name}
            editable={editable}
            themeFile={view.theme_file}
            themeInUse={themeInUse}
            savedFaults={view.theme_errors}
            release={view.release}
            defaultThemeShown={defaultThemeShown}
            onChanged={reload}
          />
        )}
        {retention && <RetentionCard setting={retention} editable={editable} onChanged={reload} />}
        {records && <RunRecordCard setting={records} editable={editable} onChanged={reload} />}
        {sizes && <SizesCard setting={sizes} editable={editable} onChanged={reload} />}
        {disabled && terms && (
          <SoftwareCard disabled={disabled} terms={terms} editable={editable} onChanged={reload} />
        )}
      </Stack>
    );
  }

  return (
    <Stack gap="relaxed">
      <PageHeader
        title="Platform settings"
        description="What holds for the whole install. A change needs no restart."
      />
      {body}
    </Stack>
  );
}
