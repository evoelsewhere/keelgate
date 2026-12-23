/** Unit tests for the Skills section: assignment, the shared-skill notes and the read-only view. */
import { describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { BUNDLE_FIXTURES } from '../../catalogs/_components/bundle-story-fixtures';
import { BUNDLE_PLUGIN } from '../../catalogs/_components/plugin-story-fixtures';
import { AgentSkillsSection, distinctSkillCount, sharedWith } from './agent-skills-section';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { bundleSkillTitle } from '../../catalogs/_types';

const [REVIEW, DESIGN, BASICS, OFFICE] = BUNDLE_FIXTURES;

describe('AgentSkillsSection', () => {
  it('counts a skill held by two assigned bundles once and names the other bundle', () => {
    // pdf is in both Engineering basics and Office documents.
    const both = [BASICS!.slug, OFFICE!.slug];
    expect(distinctSkillCount(BUNDLE_FIXTURES, both)).toBe(6);
    const pdf = OFFICE!.skills.find((s) => s.path.endsWith('pdf'))!;
    expect(sharedWith(BUNDLE_FIXTURES, both)(OFFICE!, pdf)).toEqual(['Engineering basics']);
  });

  it('distinguishes bundles with the same display name by slug', () => {
    const copy = { ...REVIEW!, slug: 'review-copy' };
    const shared = sharedWith([REVIEW!, copy], [REVIEW!.slug, copy.slug]);
    const skill = copy.skills[0]!;
    expect(shared(REVIEW!, skill)).toEqual(['Code review kit (review-copy)']);
    expect(shared(copy, skill)).toEqual(['Code review kit (code-review-kit)']);
  });

  it('assigns and unassigns a bundle', async () => {
    const onChange = vi.fn();
    renderWithProviders(
      <AgentSkillsSection
        bundles={BUNDLE_FIXTURES}
        assigned={[REVIEW!.slug]}
        readOnly={false}
        onChange={onChange}
      />,
    );

    await userEvent.click(screen.getByRole('checkbox', { name: 'Assign Design studio' }));
    expect(onChange).toHaveBeenLastCalledWith([REVIEW!.slug, DESIGN!.slug]);
    await userEvent.click(screen.getByRole('checkbox', { name: 'Assign Code review kit' }));
    expect(onChange).toHaveBeenLastCalledWith([]);
  });

  it('shows only the assigned bundles, without checkboxes, when read-only', () => {
    renderWithProviders(
      <AgentSkillsSection
        bundles={BUNDLE_FIXTURES}
        assigned={[REVIEW!.slug]}
        readOnly
        onChange={vi.fn()}
      />,
    );

    expect(screen.getByText('Code review kit')).toBeVisible();
    expect(screen.queryByText('Design studio')).not.toBeInTheDocument();
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
  });

  it('names the skills as text on a phone, where their tags do not fit', () => {
    setViewportWidth(VIEWPORT.phone);
    renderWithProviders(
      <AgentSkillsSection
        bundles={BUNDLE_FIXTURES}
        assigned={[REVIEW!.slug]}
        readOnly={false}
        onChange={vi.fn()}
      />,
    );
    const names = REVIEW!.skills.map(bundleSkillTitle).join(', ');
    expect(screen.getByText(names)).toBeInTheDocument();
    setViewportWidth(VIEWPORT.desktop);
  });

  it('shows a skeleton while the bundles load', () => {
    renderWithProviders(
      <AgentSkillsSection bundles={null} assigned={[]} readOnly={false} onChange={vi.fn()} />,
    );
    expect(screen.getByRole('status', { name: 'Loading bundles' })).toBeInTheDocument();
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
  });

  it('keeps the assigned slugs listed when the bundles fail to load', () => {
    renderWithProviders(
      <AgentSkillsSection
        bundles={null}
        error="Bundles could not be loaded."
        assigned={[REVIEW!.slug, DESIGN!.slug]}
        readOnly={false}
        onChange={vi.fn()}
      />,
    );
    expect(screen.getByText('Bundles could not be loaded.')).toBeVisible();
    expect(screen.getByText(`Assigned: ${REVIEW!.slug}, ${DESIGN!.slug}`)).toBeVisible();
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
  });

  it('says when nothing is assigned or no bundle exists', () => {
    const { rerender } = renderWithProviders(
      <AgentSkillsSection bundles={BUNDLE_FIXTURES} assigned={[]} readOnly onChange={vi.fn()} />,
    );
    expect(screen.getByText('No bundles assigned.')).toBeVisible();

    rerender(
      <AgentSkillsSection
        bundles={[]}
        assigned={[]}
        readOnly={false}
        canCreate
        onChange={vi.fn()}
      />,
    );
    expect(screen.getByText('No bundles yet.')).toBeVisible();
    expect(screen.getByRole('link', { name: /Create a bundle/ })).toHaveAttribute(
      'href',
      '/catalogs?tab=bundles',
    );
  });
});

describe("a plugin's remote servers", () => {
  const plugin = {
    ...BUNDLE_PLUGIN,
    toAccept: { codex: 1 },
    servers: [
      { name: 'linear', state: 'connected' as const, server: 'linear' },
      { name: 'slack', state: 'not_connected' as const },
    ],
  };
  const bundle = { ...REVIEW!, plugins: [plugin] };
  const show = (grants: string[]) =>
    renderWithProviders(
      <AgentSkillsSection
        bundles={[bundle]}
        assigned={[bundle.slug]}
        readOnly={false}
        onChange={vi.fn()}
        framework="codex"
        tools={{ grants }}
      />,
    );
  const notes = () => screen.getByRole('group', { name: 'What this agent will not get' });

  it('asks for a grant of a connected server the agent has no tool of', () => {
    show(['mcp:github:repo:use']);

    expect(notes()).toHaveTextContent(
      'Code Review needs the MCP server linear. This agent has no tool of it: grant them under Tools & access.',
    );
    expect(notes()).toHaveTextContent('Code Review: 1 program to accept.');
  });

  it('says which server is not connected, with a way to the plugin', () => {
    show(['mcp:linear:list_issues:use']);

    expect(notes()).toHaveTextContent(
      'Code Review names the server slack, which is not connected.',
    );
    expect(within(notes()).getAllByRole('link', { name: 'Code Review' })[0]).toHaveAttribute(
      'href',
      '/catalogs/plugins/official/code-review',
    );
  });

  it.each(['mcp:linear:use', 'mcp:linear:list_issues:use', 'mcp:use'])(
    'keeps quiet about a connected server granted by %s',
    (grant) => {
      show([grant]);

      expect(notes()).not.toHaveTextContent('linear');
    },
  );
});
