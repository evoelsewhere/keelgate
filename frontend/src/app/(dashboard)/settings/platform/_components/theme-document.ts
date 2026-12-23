/**
 * A theme's document as the controls read and write it, so that the controls and the text are one
 * thing. Comments and entries the controls do not know are kept.
 */
import {
  LineCounter,
  isAlias,
  isCollection,
  isMap,
  isScalar,
  parseDocument,
  visit,
  type Document,
  type Node,
} from 'yaml';
import type { ModeValues, ThemeFault, ThemeValues } from '../_types';

/** One change of the document: the value at a path, or null to remove it. */
export interface ThemeEdit {
  path: readonly string[];
  value: string | null;
}

export type ImageSlot = 'logo' | 'favicon';
export type FontSlot = 'fontSans' | 'fontMono';
export type Mode = keyof ModeValues;

/** The slot of the document each font is kept in. */
export const FONT_SLOTS: Record<FontSlot, string> = {
  fontSans: 'font.sans',
  fontMono: 'font.mono',
};

export const EMPTY_THEME: ThemeValues = { tokens: {}, logo: {}, favicon: {} };

const text = (value: unknown): string | undefined =>
  typeof value === 'string' && value !== '' ? value : undefined;

const record = (value: unknown): Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};

function modes(value: unknown): ModeValues {
  const { dark, light } = record(value);
  return {
    ...(text(dark) !== undefined && { dark: text(dark)! }),
    ...(text(light) !== undefined && { light: text(light)! }),
  };
}

/** What the document sets, or null for a text that cannot be read as YAML. */
export function readTheme(source: string): ThemeValues | null {
  const doc = parseDocument(source);
  if (doc.errors.length > 0) return null;
  let content: Record<string, unknown>;
  try {
    content = record(doc.toJS());
  } catch {
    return null;
  }
  const slots = record(content.slots);
  const productName = text(content.productName);
  const fontSans = text(slots[FONT_SLOTS.fontSans]);
  const fontMono = text(slots[FONT_SLOTS.fontMono]);
  return {
    tokens: Object.fromEntries(
      Object.entries(record(content.tokens)).map(([name, value]) => [name, modes(value)]),
    ),
    logo: modes(slots.logo),
    favicon: modes(slots.favicon),
    ...(productName !== undefined && { productName }),
    ...(fontSans !== undefined && { fontSans }),
    ...(fontMono !== undefined && { fontMono }),
  };
}

/** Removes the entry, and the maps it leaves empty, which would read as a mistake. */
function remove(doc: Document, path: readonly string[]): void {
  if (!doc.hasIn(path)) return;
  doc.deleteIn(path);
  for (let depth = path.length - 1; depth > 0; depth--) {
    const parent = path.slice(0, depth);
    const node = doc.getIn(parent, true);
    if (isMap(node) && node.items.length === 0) doc.deleteIn(parent);
  }
}

/** Sets the entry. A part that is there and empty, such as `tokens:` alone, becomes a map first. */
function set(doc: Document, path: readonly string[], value: string): void {
  for (let depth = 1; depth < path.length; depth++) {
    const parent = path.slice(0, depth);
    const node = doc.getIn(parent, true);
    if (isScalar(node) && node.value === null) doc.setIn(parent, doc.createNode({}));
  }
  doc.setIn(path, value);
}

/** Writes out what entries share by a YAML anchor, so that a change of one leaves the other. */
function unshare(doc: Document): void {
  let shared = false;
  visit(doc, {
    Alias(_, node) {
      shared = true;
      return node.resolve(doc)?.clone() as Node | undefined;
    },
  });
  if (!shared) return;
  visit(doc, {
    Node(_, node) {
      if (!isAlias(node) && (isScalar(node) || isCollection(node))) delete node.anchor;
    },
  });
}

const VERSION = 'keelgateVersion';

/**
 * The document with the edits made. A new one records `release`, which every theme has to name, and
 * one with nothing but that left is no theme at all.
 */
export function editTheme(
  source: string,
  edits: readonly ThemeEdit[],
  release: string | null,
): string {
  let doc: Document = parseDocument(source);
  if (doc.errors.length === 0 && doc.contents === null) {
    const comments = source.trim() === '' ? '' : `${source.trimEnd()}\n`;
    doc = parseDocument(`${comments}${VERSION}: "${release ?? '1.0.0'}"\n`);
  }
  if (doc.errors.length > 0) return source;
  try {
    // It throws for a document whose anchors multiply.
    doc.toJS();
    unshare(doc);
    for (const { path, value } of edits) {
      if (value === null) remove(doc, path);
      else set(doc, path, value);
    }
    const next = doc.toString({ lineWidth: 0 });
    const alone = isMap(doc.contents) && doc.contents.items.length === 1 && doc.has(VERSION);
    return alone && !next.includes('#') ? '' : next;
  } catch {
    // An entry of another shape, such as a list where a map belongs, is left for the person to fix.
    return source;
  }
}

/** The line, from 1, a fault is on: that of its entry, or of the closest one above that exists. */
export function lineOf(source: string, path: string): number {
  const lines = new LineCounter();
  const doc = parseDocument(source, { lineCounter: lines });
  const [broken] = doc.errors;
  if (broken) return lines.linePos(broken.pos[0]).line;
  let line = 1;
  let node: unknown = doc.contents;
  let rest = path;
  // A key can hold dots of its own, such as font.sans.
  while (rest !== '' && isMap(node)) {
    const pair = node.items.find(({ key }) => {
      const name = isScalar(key) ? String(key.value) : null;
      return name !== null && (rest === name || rest.startsWith(`${name}.`));
    });
    if (!pair || !isScalar(pair.key)) break;
    if (pair.key.range) line = lines.linePos(pair.key.range[0]).line;
    rest = rest.slice(String(pair.key.value).length + 1);
    node = pair.value;
  }
  return line;
}

const ACCENT = '--hades-raw-accent-';
const GREY = /^--hades-raw-(?:\d+|black|white|subtle|border|border-subtle|control)$/;

const sameModes = (a: ModeValues = {}, b: ModeValues = {}) =>
  a.dark === b.dark && a.light === b.light;

/** The parts of the theme that differ, in words. */
export function changedParts(before: ThemeValues, after: ThemeValues): string[] {
  const tokens = [...new Set([...Object.keys(before.tokens), ...Object.keys(after.tokens)])].filter(
    (name) => !sameModes(before.tokens[name], after.tokens[name]),
  );
  const fontChanged = (slot: FontSlot, token: string) =>
    before[slot] !== after[slot] || tokens.includes(token);
  const other = (name: string) =>
    !name.startsWith(ACCENT) && !GREY.test(name) && !name.startsWith('--hades-raw-font-');
  return [
    before.productName !== after.productName && 'name',
    tokens.some((name) => name.startsWith(ACCENT)) && 'accent',
    tokens.some((name) => GREY.test(name)) && 'greys',
    tokens.some(other) && 'other tokens',
    !sameModes(before.logo, after.logo) && 'logo',
    !sameModes(before.favicon, after.favicon) && 'favicon',
    fontChanged('fontSans', '--hades-raw-font-sans') && 'interface font',
    fontChanged('fontMono', '--hades-raw-font-mono') && 'code font',
  ].filter((part) => part !== false);
}

/** The faults of one part of the document, for the control that edits it. */
export const faultsAt = (faults: readonly ThemeFault[], path: string): ThemeFault[] =>
  faults.filter((fault) => fault.path === path || fault.path.startsWith(`${path}.`));
