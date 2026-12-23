/** The skill and bundle pages with a source that was imported or uploaded. */
import { describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { SkillHeader } from '../skills/[marketplace]/[...path]/_components/skill-header';
import { SkillDetailsCard } from '../skills/[marketplace]/[...path]/_components/skill-details-card';
import { BundleDetail } from '../bundles/[bundle]/_components/bundle-detail';
import { bundleFixture } from './bundle-story-fixtures';
import { pdfSkill } from './skills-story-fixtures';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }),
  useSearchParams: () => new URLSearchParams(window.location.search),
}));

const hrefs = () => screen.queryAllByRole('link').map((a) => a.getAttribute('href') ?? '');

describe('a skill of a stored source', () => {
  it('leads to its source and never links its hash to GitHub', () => {
    const skill = pdfSkill();
    renderWithProviders(
      <>
        <SkillHeader skill={skill} internal={false} stored={{ slug: 'acme', name: 'Acme' }} />
        <SkillDetailsCard skill={skill} stored />
      </>,
    );

    expect(screen.getByRole('link', { name: 'Acme' })).toHaveAttribute(
      'href',
      '/catalogs/sources/acme',
    );
    expect(screen.getByText('Version')).toBeVisible();
    expect(screen.queryByText('Commit')).not.toBeInTheDocument();
    expect(hrefs().filter((href) => href.includes('github.com'))).toEqual([]);
  });

  it('says Uploads where there is no repository', () => {
    renderWithProviders(
      <SkillHeader skill={pdfSkill({ repository: '' })} internal={false} stored={'unknown'} />,
    );

    expect(screen.getByText('Uploads')).toBeVisible();
    expect(hrefs().filter((href) => href.includes('github.com'))).toEqual([]);
  });
});

describe('a bundle made from a plugin', () => {
  it.each([
    [false, /Updates of the source change its skills/],
    [true, /It was edited here/],
  ])('names the plugin and whether someone edited it: %s', (edited, words) => {
    renderWithProviders(
      <BundleDetail
        initialBundle={{
          ...bundleFixture('code-review-kit'),
          fromPlugin: { source: 'acme', plugin: 'docs', edited },
        }}
        agents={[]}
        marketplaces={[]}
      />,
    );

    expect(screen.getByText(words)).toBeVisible();
    expect(screen.getByRole('link', { name: 'acme' })).toHaveAttribute(
      'href',
      '/catalogs/sources/acme',
    );
  });
});
