import type { SourceTemplate } from '@keelgate/shared/api';
import templates from './source-templates.json';

/** Test support: the templates as the API serves them. A test of the backend keeps the file in step. */
export const SOURCE_TEMPLATES = templates as SourceTemplate[];

export function sourceTemplate(id: string): SourceTemplate {
  const found = SOURCE_TEMPLATES.find((t) => t.id === id);
  if (found === undefined) throw new Error(`no template ${id}`);
  return found;
}
