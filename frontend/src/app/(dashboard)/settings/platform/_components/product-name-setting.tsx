'use client';

/** @tier 3 — settings-scoped. The product name. */

import { useState } from 'react';
import { Button, FormField, Input, Stack, Text } from '@keelgate/hades';
import type { ProductNameSetting } from '../_types';
import { SettingCard } from './setting-card';
import { useSettingChange } from './use-setting-change';

export interface ProductNameCardProps {
  setting: ProductNameSetting;
  editable: boolean;
  /** A theme file is mounted, whose name shows until one is saved. */
  themeFile: boolean;
  onChanged: () => void;
}

export function ProductNameCard({ setting, editable, themeFile, onChanged }: ProductNameCardProps) {
  const [draft, setDraft] = useState<string | null>(null);
  const change = useSettingChange('product_name', onChanged, () => setDraft(null));
  const value = draft ?? setting.value;
  const canChange = editable && setting.source !== 'file';
  const ready = draft !== null && draft.trim() !== '' && draft.trim() !== setting.value;

  async function save() {
    if (ready && (await change.save(value.trim(), setting.version))) setDraft(null);
  }

  return (
    <SettingCard
      title="Product name"
      description="Shown in the console, on the sign-in page and in what agents and tools write. A running agent container keeps the old name."
      setting={setting}
      defaultText={setting.default}
      error={change.error}
      saved={change.saved}
      actions={
        canChange && (
          <>
            <Button size="sm" disabled={!ready || change.busy} onClick={() => void save()}>
              Save name
            </Button>
            {setting.source === 'console' && (
              <Button
                variant="ghost"
                size="sm"
                disabled={change.busy}
                onClick={() => {
                  setDraft(null);
                  void change.restore();
                }}
              >
                Restore default name
              </Button>
            )}
          </>
        )
      }
    >
      <Stack gap="snug" maxWidth="prose">
        <FormField label="Name" hint="Up to 40 letters, digits, spaces and . - & '">
          <Input
            value={value}
            maxLength={40}
            readOnly={!canChange}
            onChange={(e) => {
              setDraft(e.target.value);
              change.clear();
            }}
          />
        </FormField>
        {themeFile && setting.source === 'default' && (
          <Text size="caption" color="muted">
            Until a name is saved here, the console shows the name of the theme file.
          </Text>
        )}
      </Stack>
    </SettingCard>
  );
}
