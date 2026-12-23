'use client';

/**
 * @tier 3 — settings-scoped. The theme: edited as its document, checked by the server, previewed on
 * this page, and only then saved.
 */

import { useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Alert,
  BrandLogo,
  Button,
  Callout,
  ConfirmDialog,
  FormField,
  Grid,
  Input,
  Stack,
  Text,
  Textarea,
} from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { ThemeCheckResult, ThemeFault, ThemeSetting } from '../_types';
import { checkThemeText } from '../_services/settings-api';
import { SettingCard } from './setting-card';
import { COMMON_FIELDS, readFields, writeField } from './theme-document';
import { downloadText, previewTheme } from './theme-preview';
import { useSettingChange } from './use-setting-change';

type Passed = Extract<ThemeCheckResult, { ok: true }>;

const RECOVERY_ADDRESS = '/settings/platform?theme=default';

function Faults({ title, faults }: { title: string; faults: ThemeFault[] }) {
  return (
    <Alert variant="error">
      <Stack gap="tight">
        <Text size="supporting" weight="emphasis">
          {title}
        </Text>
        {faults.map((fault) => (
          <Text key={`${fault.path}:${fault.message}`} size="caption">
            {`${fault.path || 'document'}: ${fault.message}`}
          </Text>
        ))}
      </Stack>
    </Alert>
  );
}

export interface ThemeCardProps {
  setting: ThemeSetting;
  editable: boolean;
  themeFile: boolean;
  /** Why the saved theme is not in use. */
  savedFaults: ThemeFault[];
  release: string | null;
  /** This page was opened with the default theme. */
  defaultThemeShown: boolean;
  onChanged: () => void;
}

export function ThemeCard({
  setting,
  editable,
  themeFile,
  savedFaults,
  release,
  defaultThemeShown,
  onChanged,
}: ThemeCardProps) {
  const router = useRouter();
  const brand = useBrand();
  const [draft, setDraft] = useState<string | null>(null);
  const [checking, setChecking] = useState(false);
  /** The outcome of the last check, and the text it was of. */
  const [check, setCheck] = useState<{ text: string; result: ThemeCheckResult } | null>(null);
  const [checkError, setCheckError] = useState<string | null>(null);
  const [preview, setPreview] = useState<Passed | null>(null);
  const [restoring, setRestoring] = useState(false);
  /** A theme was saved here, so the way out of an unreadable one is told. */
  const [recovery, setRecovery] = useState(false);
  const change = useSettingChange('theme', onChanged, () => setDraft(null));

  const saved = setting.value ?? '';
  const text = draft ?? saved;
  const canChange = editable && !themeFile;
  const current = check?.text === text ? check.result : null;
  const fields = readFields(text);
  const ready = current?.ok === true && text !== saved;

  useEffect(() => {
    if (!preview) return;
    const end = previewTheme(preview.css);
    // A preview that cannot be read is left with the keyboard.
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setPreview(null);
    };
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
      end();
    };
  }, [preview]);

  function edit(next: string) {
    setDraft(next);
    setPreview(null);
    setCheckError(null);
    change.clear();
  }

  async function runCheck() {
    setChecking(true);
    setCheckError(null);
    change.clear();
    const res = await checkThemeText(text);
    setChecking(false);
    if (!res.ok) return setCheckError(res.message);
    setCheck({ text, result: res.data });
    setPreview(res.data.ok ? res.data : null);
  }

  // The layout draws the theme, so it has to be rendered again.
  function redraw() {
    setDraft(null);
    setCheck(null);
    setPreview(null);
    router.refresh();
  }

  async function save() {
    if (ready && (await change.save(text, setting.version))) {
      setRecovery(true);
      redraw();
    }
  }

  async function restore() {
    const done = await change.restore();
    setRestoring(false);
    if (done) {
      setRecovery(false);
      redraw();
    }
  }

  return (
    <>
      <SettingCard
        title="Theme"
        description="Colours, fonts, logo and favicon of the console and the sign-in page. A theme names images and fonts by address, and each visitor's browser loads them from there."
        setting={setting}
        defaultText="no theme"
        error={change.error ?? checkError}
        saved={change.saved}
        actions={
          <>
            {canChange && (
              <>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={checking || text.trim() === ''}
                  onClick={() => void runCheck()}
                >
                  {checking ? 'Checking…' : 'Check and preview'}
                </Button>
                <Button size="sm" disabled={!ready || change.busy} onClick={() => void save()}>
                  Save theme
                </Button>
              </>
            )}
            {preview && (
              <Button variant="ghost" size="sm" onClick={() => setPreview(null)}>
                Stop preview
              </Button>
            )}
            {saved !== '' && (
              <Button variant="ghost" size="sm" onClick={() => downloadText('theme.yaml', text)}>
                Download
              </Button>
            )}
            {canChange && setting.source === 'console' && (
              <Button
                variant="ghost"
                size="sm"
                disabled={change.busy}
                onClick={() => setRestoring(true)}
              >
                Restore default theme
              </Button>
            )}
          </>
        }
      >
        {themeFile && (
          <Callout>
            A theme file is mounted on the console. It wins over any theme saved here, so the theme
            is changed in that file.
          </Callout>
        )}
        {defaultThemeShown && (
          <Callout>This page is drawn with the default theme, for you only.</Callout>
        )}
        {savedFaults.length > 0 && !themeFile && (
          <Faults
            title="The saved theme is not in use: the console shows the default."
            faults={savedFaults}
          />
        )}
        {canChange && fields && (
          <Grid cols={{ base: 1, md: 2 }} gap="cozy">
            {COMMON_FIELDS.map(({ field, label, mono }) => (
              <FormField key={field} label={label}>
                <Input
                  mono={mono}
                  value={fields[field]}
                  onChange={(e) => edit(writeField(text, field, e.target.value, release))}
                />
              </FormField>
            ))}
          </Grid>
        )}
        {(canChange || saved !== '') && (
          <FormField
            label="Theme document (YAML)"
            {...(current?.ok === false && { error: 'The theme has errors, listed below.' })}
          >
            <Textarea
              mono
              rows={12}
              resize="vertical"
              spellCheck={false}
              readOnly={!canChange}
              hasError={current?.ok === false}
              placeholder={`keelgateVersion: "${release ?? '1.0.0'}"`}
              value={text}
              onChange={(e) => edit(e.target.value)}
            />
          </FormField>
        )}
        {canChange && (
          <Stack maxWidth="prose">
            <FormField label="Load a file">
              <Input
                type="file"
                accept=".yaml,.yml"
                onChange={(e) => {
                  const input = e.currentTarget;
                  const file = input.files?.[0];
                  if (!file) return;
                  void file.text().then((content) => {
                    edit(content);
                    // The same file can then be chosen again.
                    input.value = '';
                  });
                }}
              />
            </FormField>
          </Stack>
        )}
        {current?.ok === false && <Faults title="Not saved yet" faults={current.errors} />}
        {change.faults.length > 0 && <Faults title="Refused" faults={change.faults} />}
        {current?.ok && current.warnings.length > 0 && (
          <Callout variant="warning">
            <Stack gap="tight">
              {current.warnings.map((w) => (
                <Text key={`${w.path}:${w.message}`} size="caption">
                  {`${w.path}: ${w.message}`}
                </Text>
              ))}
            </Stack>
          </Callout>
        )}
        {current?.ok && current.ignored.length > 0 && (
          <Text size="caption" color="muted">
            {`Ignored by this release: ${current.ignored.join(', ')}`}
          </Text>
        )}
        {preview && (
          <Callout>
            <Stack gap="snug" role="status">
              <Text size="supporting">
                Preview: this page is drawn with the theme, for you only. Press Escape or reload to
                end it.
              </Text>
              <Stack direction="horizontal" align="center" gap="snug" wrap>
                <BrandLogo dark={preview.logo.dark} light={preview.logo.light} />
                <Text as="span" weight="emphasis">
                  {preview.product_name ?? brand.productName}
                </Text>
              </Stack>
            </Stack>
          </Callout>
        )}
        {recovery && (
          <Callout variant="success">
            {`If a page becomes hard to read, open ${RECOVERY_ADDRESS}. It draws the page with the default theme, so that the theme can be replaced.`}
          </Callout>
        )}
      </SettingCard>
      {restoring && (
        <ConfirmDialog
          open
          title="Restore the default theme?"
          description="The saved theme is removed. Download it first if you want it again."
          confirmLabel="Restore default"
          confirming={change.busy}
          onClose={() => setRestoring(false)}
          onConfirm={() => void restore()}
        />
      )}
    </>
  );
}
