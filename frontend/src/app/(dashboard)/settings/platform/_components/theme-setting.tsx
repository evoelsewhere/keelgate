'use client';

/**
 * @tier 3 — settings-scoped. The theme editor: controls on one side and a picture of the product on
 * the other. The controls and the document under "Advanced" edit one text, and a bar saves it.
 */

import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Button,
  Callout,
  ConfirmDialog,
  FormField,
  Heading,
  Icon,
  Input,
  SaveBar,
  Stack,
  Text,
} from '@keelgate/hades';
import { useFitsTable } from '@keelgate/components';
import { defaultTheme } from '@keelgate/theme/default';
import type { ProductNameSetting, ThemeFault, ThemeSetting, ThemeValues } from '../_types';
import { HALVES, SettingHead, SettingRegion } from './setting-card';
import { Fold, SettingGroup } from './setting-group';
import { ThemeColourControls } from './theme-colour-controls';
import {
  EMPTY_THEME,
  changedParts,
  editTheme,
  faultsAt,
  readTheme,
  type ThemeEdit,
} from './theme-document';
import { ThemeFontControls } from './theme-font-control';
import { Faults, ThemeImageControl } from './theme-image-control';
import { ThemePicture } from './theme-picture';
import { downloadText, previewTheme } from './theme-preview';
import { ThemeSummary } from './theme-summary';
import { ThemeTextField } from './theme-text-field';
import { useSettingChange } from './use-setting-change';
import { checkTheme, useThemeCheck } from './use-theme-check';
import { useThemeFonts } from './use-theme-fonts';

const RECOVERY_ADDRESS = '/settings/platform?theme=default';

/** The icon the product comes with, which Next serves from app/icon.svg. */
const DEFAULT_FAVICON = { dark: '/icon.svg', light: '/icon.svg' };

/** The words of a quiet button stand in line with what is above and below them. */
const FLUSH = { marginInline: -12 };

/** The parts a control names its own faults at. The rest is said under "Advanced". */
const NAMED_PARTS = ['slots.logo', 'slots.favicon', 'slots.font.sans', 'slots.font.mono'];

function PreviewPane({
  values,
  fonts,
  beside = false,
  children,
}: {
  values: ThemeValues;
  fonts: ReturnType<typeof useThemeFonts>;
  /** Stands between two parts of the controls: beside both, or below the first on a phone. */
  beside?: boolean;
  children?: ReactNode;
}) {
  // Only where the two halves stand side by side: in one column a sticky picture would cover what follows it.
  const sideBySide = useFitsTable();
  return (
    <Stack
      gap="cozy"
      minWidth="none"
      paddingBottom={beside ? 'relaxed' : 'none'}
      style={{
        ...(sideBySide && { position: 'sticky', top: 16 }),
        ...(beside && { gridRow: 'span 2' }),
      }}
    >
      {/* As high as the heading of the controls beside it, whatever button it holds. */}
      <Stack
        direction="horizontal"
        align="center"
        justify="between"
        gap="snug"
        wrap
        style={{ marginBlock: -5 }}
      >
        <Heading variant="label" level={3}>
          Preview
        </Heading>
        {children}
      </Stack>
      <ThemePicture values={values} fonts={fonts.loaded} />
    </Stack>
  );
}

/** A theme that is seen and not changed: its values beside its picture. */
export function ThemeInUse({ values }: { values: ThemeValues }) {
  const fonts = useThemeFonts(values);
  return (
    <Stack style={HALVES}>
      <ThemeSummary values={values} />
      <PreviewPane values={values} fonts={fonts} />
    </Stack>
  );
}

export interface ThemeCardProps {
  setting: ThemeSetting;
  /** The product name set above, which replaces the one of the theme. */
  productName: ProductNameSetting | undefined;
  editable: boolean;
  themeFile: boolean;
  /** The theme the console is drawn with: that of the mounted file, when there is one. */
  themeInUse: ThemeValues | null;
  /** Why the saved theme is not in use. */
  savedFaults: ThemeFault[];
  release: string | null;
  /** This page was opened with the default theme. */
  defaultThemeShown: boolean;
  onChanged: () => void;
}

export function ThemeCard(props: ThemeCardProps) {
  const { setting, editable, themeFile, themeInUse, savedFaults, defaultThemeShown } = props;
  const canChange = editable && !themeFile;
  const [restoring, setRestoring] = useState(false);
  return (
    <SettingRegion title="Theme">
      <Stack direction="horizontal" align="start" justify="between" gap="comfortable" wrap>
        <Stack minWidth="none" style={{ flex: '1 1 20rem' }}>
          <SettingHead
            title="Theme"
            description="Colours, logo, favicon and fonts of the console and the sign-in page."
            setting={themeFile ? { ...setting, source: 'file' } : setting}
            defaultText="the look the product comes with"
          />
        </Stack>
        {canChange && setting.source === 'console' && (
          <Button variant="ghost" size="sm" style={FLUSH} onClick={() => setRestoring(true)}>
            Restore default theme
          </Button>
        )}
      </Stack>
      {themeFile && (
        <Callout>
          <Text size="supporting">
            A theme file is mounted on the console. It wins over any theme saved here, so the theme
            is changed in that file.
          </Text>
        </Callout>
      )}
      {defaultThemeShown && (
        <Callout>
          <Text size="supporting">This page is drawn with the default theme, for you only.</Text>
        </Callout>
      )}
      {savedFaults.length > 0 && !themeFile && (
        <Alert variant="error">
          <Text size="supporting">
            The saved theme has faults, so the console shows the default. They are named below.
          </Text>
        </Alert>
      )}
      {!canChange && !themeFile && <Faults faults={savedFaults} />}
      {canChange ? (
        <ThemeEditor {...props} restoring={restoring} onRestoring={setRestoring} />
      ) : (
        <ThemeInUse
          values={(themeFile ? themeInUse : readTheme(setting.value ?? '')) ?? EMPTY_THEME}
        />
      )}
    </SettingRegion>
  );
}

function ThemeEditor({
  setting,
  productName,
  release,
  onChanged,
  restoring,
  onRestoring,
}: ThemeCardProps & { restoring: boolean; onRestoring: (open: boolean) => void }) {
  const router = useRouter();
  const [draft, setDraft] = useState<string | null>(null);
  const change = useSettingChange('theme', onChanged, () => setDraft(null));
  const [trying, setTrying] = useState(false);
  const [advanced, setAdvanced] = useState<boolean | null>(null);
  /** A theme was saved here, so the way out of an unreadable one is told. */
  const [recovery, setRecovery] = useState(false);
  /** The theme that "Restore default" removed, until the page is left. */
  const [removed, setRemoved] = useState<string | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);

  /** What was just saved, until the settings are read again. */
  const [sent, setSent] = useState<string | null>(null);
  const [seen, setSeen] = useState(setting);
  if (seen !== setting) {
    setSeen(setting);
    setSent(null);
  }

  const saved = sent ?? setting.value ?? '';
  const text = draft ?? saved;
  /** For a change that ends later, such as an upload: others were made meanwhile. */
  const latest = useRef(text);
  useEffect(() => {
    latest.current = text;
  }, [text]);
  const read = useMemo(() => readTheme(text), [text]);
  /** The last text that could be read, so that a half-typed line does not empty the page. */
  const [known, setKnown] = useState<ThemeValues>(read ?? EMPTY_THEME);
  if (read && read !== known) setKnown(read);
  const values = read ?? known;

  const check = useThemeCheck(text, release);
  // A fault the server alone finds, such as a stored file that is gone.
  const faults = [...check.faults, ...(check.faults.length === 0 ? change.faults : [])];
  const fonts = useThemeFonts(values);
  const parts = changedParts(readTheme(saved) ?? EMPTY_THEME, values);
  const dirty = draft !== null && draft !== saved;
  const unplaced = faults.filter(
    (fault) => !NAMED_PARTS.some((part) => faultsAt([fault], part).length > 0),
  );
  const advancedOpen = advanced ?? unplaced.length > 0;
  // The name has one place: the setting above the theme, once it sets the name.
  const nameAbove = productName !== undefined && productName.source !== 'default';
  const nameHere = !nameAbove && (readTheme(saved)?.productName ?? '') !== '';

  const css = trying ? check.css : null;
  useEffect(() => {
    if (css === null) return;
    return previewTheme(css);
  }, [css]);

  useEffect(() => {
    if (!trying) return;
    // A look that cannot be read is left with the keyboard.
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setTrying(false);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [trying]);

  useEffect(() => {
    if (!dirty) return;
    const onLeave = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener('beforeunload', onLeave);
    return () => window.removeEventListener('beforeunload', onLeave);
  }, [dirty]);

  function write(next: string) {
    latest.current = next;
    setDraft(next === saved ? null : next);
    setRecovery(false);
    change.clear();
  }

  const edit = (edits: ThemeEdit[]) => write(editTheme(latest.current, edits, release));

  // The layout draws the theme, so it has to be rendered again.
  function redraw(now: string) {
    setSent(now);
    setDraft(null);
    setTrying(false);
    router.refresh();
  }

  async function store(next: string) {
    if (!(await change.save(next, setting.version))) return;
    setRecovery(true);
    setRemoved(null);
    redraw(next);
  }

  async function save() {
    // An empty document is no theme, so what is saved is the default.
    if (text.trim() === '') return restore();
    // The check of the last keystroke may still be on its way.
    if ((await checkTheme(text, release)).faults.length === 0) await store(text);
  }

  async function restore() {
    // A failure is said in the dialog, or in the bar for an emptied theme.
    if (!(await change.restore())) return;
    onRestoring(false);
    setRecovery(false);
    setRemoved(saved || null);
    redraw('');
  }

  // Nothing can be written into a document that cannot be read.
  const waiting = read === null && { inert: true, style: { opacity: 0.5 } };

  const nameField = (
    <FormField
      label="Name in the theme"
      {...(nameAbove && { hint: 'The product name set above is shown in place of this one.' })}
    >
      <Input
        value={values.productName ?? ''}
        maxLength={40}
        onChange={(e) => edit([{ path: ['productName'], value: e.target.value || null }])}
      />
    </FormField>
  );

  return (
    <>
      {removed !== null && (
        <Callout variant="success">
          <Stack direction="horizontal" align="center" justify="between" gap="cozy" wrap>
            <Text size="supporting" {...{ role: 'status' }}>
              The default theme is back. You can take this back until you leave the page.
            </Text>
            <Button
              variant="secondary"
              size="sm"
              disabled={change.busy || setting.source !== 'default'}
              onClick={() => void store(removed)}
            >
              Undo
            </Button>
          </Stack>
          {change.error && !dirty && (
            <Text size="supporting" color="status-error" {...{ role: 'alert' }}>
              {change.error}
            </Text>
          )}
        </Callout>
      )}
      {recovery && (
        <Callout variant="success">
          <Text size="supporting" {...{ role: 'status' }}>
            {`Theme saved. If a page is ever hard to read, open ${RECOVERY_ADDRESS}: it is drawn with the default theme, so that you can change this one.`}
          </Text>
        </Callout>
      )}
      {/* The colours come first, so that on a phone the picture is right below them. */}
      <Stack style={{ ...HALVES, gridTemplateRows: 'auto 1fr', rowGap: 0 }}>
        <Stack minWidth="none" {...waiting}>
          <ThemeColourControls tokens={values.tokens} onEdit={edit} />
        </Stack>
        <PreviewPane values={values} fonts={fonts} beside>
          <Button
            variant="ghost"
            size="sm"
            style={FLUSH}
            aria-pressed={trying}
            disabled={!trying && check.css === null}
            onClick={() => setTrying(!trying)}
          >
            <Icon name={trying ? 'close' : 'eye'} size="2xs" />
            {trying ? 'Stop trying it' : 'Try it on the whole console'}
          </Button>
          {css !== null && (
            <Text size="caption" color="muted" {...{ role: 'status' }}>
              The whole console has these colours and fonts, for you only. Escape ends it.
            </Text>
          )}
        </PreviewPane>
        <Stack gap="none" minWidth="none">
          <Stack gap="none" minWidth="none" {...waiting}>
            {nameHere && <SettingGroup title="Name">{nameField}</SettingGroup>}
            <ThemeImageControl
              slot="logo"
              title="Logo"
              hint="An SVG up to 200 KB. Drop it on the picture."
              size={28}
              values={values}
              fallback={defaultTheme.logo}
              faults={faults}
              onEdit={edit}
            />
            <ThemeImageControl
              slot="favicon"
              title="Favicon"
              hint="The small picture in the browser tab, square."
              size={32}
              values={values}
              fallback={DEFAULT_FAVICON}
              faults={faults}
              onEdit={edit}
            />
            <ThemeFontControls values={values} fonts={fonts} faults={faults} onEdit={edit} />
          </Stack>
          <Stack
            minWidth="none"
            paddingTop="comfortable"
            style={{ borderTop: '1px solid var(--color-border-subtle)' }}
          >
            <Fold label="Advanced" open={advancedOpen} onOpenChange={setAdvanced}>
              {!nameHere && nameField}
              <Stack direction="horizontal" align="end" justify="between" gap="snug" wrap>
                <Stack gap="tight" minWidth="none">
                  <Text as="span" size="supporting" weight="emphasis">
                    Theme document
                  </Text>
                  <Text as="span" size="caption" color="muted">
                    The same theme as YAML
                  </Text>
                </Stack>
                <Stack direction="horizontal" gap="snug">
                  <Button variant="ghost" size="sm" onClick={() => fileInput.current?.click()}>
                    Load a file
                  </Button>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={text === ''}
                    onClick={() => downloadText('theme.yaml', text)}
                  >
                    Download
                  </Button>
                </Stack>
              </Stack>
              <Input
                ref={fileInput}
                type="file"
                hidden
                accept=".yaml,.yml"
                aria-label="Theme document, file"
                onChange={(e) => {
                  const input = e.currentTarget;
                  const file = input.files?.[0];
                  if (!file) return;
                  void file.text().then((content) => {
                    write(content);
                    // The same file can then be chosen again.
                    input.value = '';
                  });
                }}
              />
              <ThemeTextField
                value={text}
                faults={faults}
                readOnly={false}
                placeholder={`keelgateVersion: "${release ?? '1.0.0'}"`}
                onChange={write}
              />
              {read === null && (
                <Text size="caption" color="muted">
                  The controls wait until the document can be read.
                </Text>
              )}
              {check.ignored.length > 0 && (
                <Text size="caption" color="muted">
                  {`This release does not know and leaves out: ${check.ignored.join(', ')}`}
                </Text>
              )}
            </Fold>
            {!advancedOpen && <Faults faults={unplaced} />}
          </Stack>
        </Stack>
      </Stack>
      <SaveBar
        visible={dirty}
        saving={change.busy}
        saveDisabled={faults.length > 0 || sent !== null}
        error={change.faults.length > 0 ? null : change.error}
        dirtyLabel={
          faults.length > 0
            ? `${faults.length === 1 ? '1 fault' : `${faults.length} faults`} to fix`
            : `Changed: ${parts.join(', ') || 'document'}`
        }
        saveLabel="Save theme"
        onSave={() => void save()}
        onDiscard={() => {
          setDraft(null);
          setTrying(false);
          change.clear();
        }}
      />
      {restoring && (
        <ConfirmDialog
          open
          title="Restore the default theme?"
          description={`The console and the sign-in page go back to the look the product comes with. You can take this back until you leave this page.${dirty ? ' Changes you have not saved are lost.' : ''}`}
          confirmLabel="Restore default"
          confirming={change.busy}
          error={change.error}
          onClose={() => onRestoring(false)}
          onConfirm={() => void restore()}
        />
      )}
    </>
  );
}
