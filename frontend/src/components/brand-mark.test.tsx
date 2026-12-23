import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { AGENT_FRAMEWORKS } from '@keelgate/shared/agent-frameworks';
import { Branded, brandIcon, ModelMark } from './brand-mark';

describe('brandIcon', () => {
  it('knows every harness', () => {
    for (const { id } of AGENT_FRAMEWORKS) expect(brandIcon(id)).toBe(id);
  });

  it.each([
    ['bedrock:aus', 'bedrock'],
    ['vertexai', 'vertex-ai'],
    ['compatible:openrouter', 'openrouter'],
    ['google', 'gemini'],
    ['Anthropic', 'anthropic'],
  ])('finds the mark of %s', (name, icon) => {
    expect(brandIcon(name)).toBe(icon);
  });

  it('has none for a name it does not know', () => {
    expect(brandIcon('compatible:local-models')).toBeUndefined();
    expect(brandIcon('')).toBeUndefined();
  });
});

describe('ModelMark', () => {
  const mark = (family: string) =>
    render(<ModelMark family={family} />)
      .container.querySelector('svg')
      ?.getAttribute('class');

  it("shows Claude's mark for a model of Anthropic, and a neutral one for an unknown family", () => {
    expect(mark('anthropic')).toContain('lucide-claude');
    expect(mark('acme')).toContain('lucide-cpu');
  });
});

describe('Branded', () => {
  it('hides the mark from assistive technology, as the name is written', () => {
    const { container } = render(<Branded name="codex">Codex</Branded>);
    expect(screen.getByText('Codex')).toBeInTheDocument();
    expect(container.querySelector('svg')).toHaveAttribute('aria-hidden', 'true');
  });

  it('shows only the name when there is no mark', () => {
    const { container } = render(<Branded name="acme">Acme</Branded>);
    expect(screen.getByText('Acme')).toBeInTheDocument();
    expect(container.querySelector('svg')).toBeNull();
  });
});
