import { describe, expect, it } from 'vitest';
import {
  CLAUDE_PLUGIN,
  NESTED_SKILL,
  OPTIONS_PLUGIN,
  PLUGIN_FIXTURES,
  RUN_SKILLS,
  nestedSkillFile,
  pluginFile,
} from './plugin-story-fixtures';

describe('plugin fixtures', () => {
  it.each(PLUGIN_FIXTURES)('$name names each part once, with a file it holds', (plugin) => {
    const ids = plugin.components.map((c) => c.id);
    const paths = plugin.files.map((f) => f.path);

    expect(new Set(ids).size).toBe(ids.length);
    plugin.components.forEach((c) => expect(paths).toContain(c.file));
  });

  it('hold every connection state and every status of a part', () => {
    const states = OPTIONS_PLUGIN.components.map((c) => c.connection?.state);
    const statuses = RUN_SKILLS.plugins!.flatMap((p) => p.parts.map((part) => part.status));

    expect(states).toEqual(['connected', 'not_connected', 'changed', 'impossible']);
    expect(new Set(statuses)).toEqual(
      new Set(['delivered', 'not_accepted', 'unused', 'gateway', 'blocked']),
    );
  });

  it('answer files the way the file routes do', () => {
    expect(pluginFile('assets/logo.png')).toMatchObject({ encoding: 'base64' });
    expect(nestedSkillFile('canvas-fonts/Lora-Regular.ttf')).toMatchObject({ content: '' });
    expect(nestedSkillFile('references/schema.xsd')).toMatchObject({ tooLarge: true });
    expect(CLAUDE_PLUGIN.programs).toEqual({ total: 3, accepted: 1 });
    expect(NESTED_SKILL.references?.map((r) => r.status)).toContain('missing');
  });
});
