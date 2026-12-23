/**
 * The common fields of a theme, read from and written into the document a person edits, so that the
 * fields and the text are one thing. Comments and entries the fields do not know are kept.
 */
import { parseDocument } from 'yaml';

export const COMMON_FIELDS = [
  { field: 'productName', label: 'Name in the theme', mono: false },
  { field: 'accentDark', label: 'Accent colour, dark', mono: true },
  { field: 'accentLight', label: 'Accent colour, light', mono: true },
  { field: 'logoDark', label: 'Logo address, dark', mono: true },
  { field: 'logoLight', label: 'Logo address, light', mono: true },
] as const;

export type CommonField = (typeof COMMON_FIELDS)[number]['field'];

/** The accent family: the colour itself, its hover and its border. */
const ACCENT_TOKENS = ['400', '300', '500', '600'].map((n) => `--hades-raw-accent-${n}`);

const PATHS: Record<CommonField, string[][]> = {
  productName: [['productName']],
  accentDark: ACCENT_TOKENS.map((token) => ['tokens', token, 'dark']),
  accentLight: ACCENT_TOKENS.map((token) => ['tokens', token, 'light']),
  logoDark: [['slots', 'logo', 'dark']],
  logoLight: [['slots', 'logo', 'light']],
};

/** The values of the fields, or null for a text that cannot be read as YAML. */
export function readFields(text: string): Record<CommonField, string> | null {
  const doc = parseDocument(text);
  if (doc.errors.length > 0) return null;
  const read = (field: CommonField) => {
    try {
      const value: unknown = doc.getIn(PATHS[field][0]!);
      return typeof value === 'string' ? value : '';
    } catch {
      return '';
    }
  };
  return {
    productName: read('productName'),
    accentDark: read('accentDark'),
    accentLight: read('accentLight'),
    logoDark: read('logoDark'),
    logoLight: read('logoLight'),
  };
}

/**
 * The text with the field set, or removed when the value is empty. A new document records
 * `release`, which every theme has to name.
 */
export function writeField(
  text: string,
  field: CommonField,
  value: string,
  release: string | null,
): string {
  const doc = parseDocument(
    text.trim() === '' ? `keelgateVersion: "${release ?? '1.0.0'}"\n` : text,
  );
  if (doc.errors.length > 0) return text;
  try {
    for (const path of PATHS[field]) {
      if (value !== '') {
        doc.setIn(path, value);
        continue;
      }
      if (!doc.hasIn(path)) continue;
      doc.deleteIn(path);
      // An empty map left behind would read as a mistake.
      for (let depth = path.length - 1; depth > 0; depth--) {
        const parent = path.slice(0, depth);
        const node = doc.getIn(parent) as { items?: unknown[] } | undefined;
        if (node?.items?.length === 0) doc.deleteIn(parent);
      }
    }
    return doc.toString();
  } catch {
    // An entry of another shape, such as a list where a map belongs, is left for the person to fix.
    return text;
  }
}
