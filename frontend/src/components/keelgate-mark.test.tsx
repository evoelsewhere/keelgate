import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { KeelgateMark } from './keelgate-mark';

const paths = (root: ParentNode) =>
  [...root.querySelectorAll('path')].map((p) => p.getAttribute('d'));

describe('KeelgateMark', () => {
  it('draws the arches of the app icon, so the two cannot drift apart', () => {
    const icon = readFileSync(join(process.cwd(), 'src/app/icon.svg'), 'utf8');
    const { container } = render(<KeelgateMark size={24} />);
    const drawn = paths(container);
    expect(drawn).toHaveLength(2);
    for (const d of drawn) expect(icon).toContain(`d="${d}"`);
  });

  it('draws one arch alone for each part', () => {
    const gate = paths(render(<KeelgateMark size={24} part="gate" />).container);
    const keel = paths(render(<KeelgateMark size={24} part="keel" />).container);
    expect(gate).toHaveLength(1);
    expect(keel).toHaveLength(1);
    expect(gate).not.toEqual(keel);
  });

  it('uses one colour in the mono tone', () => {
    const { container } = render(<KeelgateMark size={24} tone="mono" />);
    const strokes = [...container.querySelectorAll('path')].map((p) => p.getAttribute('stroke'));
    expect(new Set(strokes).size).toBe(1);
  });
});
