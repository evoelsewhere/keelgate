/** The run rail's plugins: catalog and repository apart, each part by what became of it. */
import { describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { RUN_SKILLS } from '../../../../../../(dashboard)/catalogs/_components/plugin-story-fixtures';
import { runBundles, runPlugins } from '../_lib/to-run-view';
import { RunCatalog } from './run-plugins';

const show = (scopes: string[]) =>
  renderWithProviders(
    <RunCatalog plugins={runPlugins(RUN_SKILLS)} bundles={null} renderSkill={() => null} />,
    { scopes },
  );

describe('RunCatalog', () => {
  it('keeps the repository apart and offers to import it', async () => {
    show(['skills:write']);

    const repository = within(screen.getByRole('group', { name: 'From the repository' }));
    await userEvent.click(repository.getByRole('button', { name: /acme\/web/ }));

    expect(repository.getByRole('group', { name: 'Not used' })).toHaveTextContent(
      '.claude/settings.json',
    );
    // A repository's hooks and servers are never waiting for anyone.
    expect(repository.queryByRole('group', { name: 'Waits for an admin' })).toBeNull();
    expect(repository.getAllByText(/reads it from the repository itself/)).toHaveLength(1);
    expect(repository.getByRole('link', { name: 'Import from this repository' })).toHaveAttribute(
      'href',
      '/catalogs?add=acme%2Fweb',
    );
  });

  it('says which parts wait, and offers no import without the scope', async () => {
    show([]);

    await userEvent.click(screen.getByRole('button', { name: /Code Review/ }));
    await userEvent.click(screen.getByRole('button', { name: /acme\/web/ }));

    expect(screen.getByRole('group', { name: 'Waits for an admin' })).toBeVisible();
    expect(screen.queryByRole('link', { name: 'Import from this repository' })).toBeNull();
  });

  it('has no heading for a catalog that brought nothing', () => {
    const fromRepository = runPlugins(RUN_SKILLS).filter((v) => v.plugin.origin === 'repository');
    renderWithProviders(
      <RunCatalog plugins={fromRepository} bundles={[]} renderSkill={() => null} />,
    );
    expect(screen.queryByText('From the catalog')).toBeNull();
    expect(screen.getByText('From the repository')).toBeInTheDocument();
  });

  it('leaves a bundle whose plugin is shown out of the bundle groups', () => {
    const skills = {
      ...RUN_SKILLS,
      bundles: [{ slug: 'code-review', name: 'Code review', skills: [] }],
    };

    expect(runBundles(skills)).toEqual([]);
  });
});
