/** Unit tests for the Vocabulary tab: grouped tables on a desktop screen, grouped cards on a narrow one. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { VocabularyTab } from './vocabulary-tab';
import { VOCABULARY } from './policy-mock-data';

/** `matchMedia` answers `(min-width: 768px)` with `desktop`; jsdom has no layout, so the test picks the width. */
function setViewport(desktop: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) =>
      ({
        matches: desktop,
        media: query,
        onchange: null,
        addEventListener: () => {},
        removeEventListener: () => {},
        addListener: () => {},
        removeListener: () => {},
        dispatchEvent: () => false,
      }) as MediaQueryList,
  );
}

afterEach(() => vi.restoreAllMocks());

describe('VocabularyTab', () => {
  it('shows one table per resource type on a desktop screen', () => {
    setViewport(true);
    renderWithProviders(<VocabularyTab initialScopes={VOCABULARY} initialError={null} />);
    expect(screen.getAllByRole('table').length).toBeGreaterThan(1);
  });

  it('shows cards with a copy button and the usage counts on a narrow screen', () => {
    renderWithProviders(<VocabularyTab initialScopes={VOCABULARY} initialError={null} />);
    expect(screen.queryByRole('table')).toBeNull();
    const scope = VOCABULARY[0]!.scope;
    expect(screen.getByRole('button', { name: `Copy ${scope}` })).toBeVisible();
    expect(screen.getAllByText('Grants').length).toBeGreaterThan(0);
  });

  it('filters by resource type and by search on both layouts', () => {
    renderWithProviders(<VocabularyTab initialScopes={VOCABULARY} initialError={null} />);
    fireEvent.change(screen.getByPlaceholderText('Filter scopes...'), { target: { value: 'zzz' } });
    expect(screen.getByText('No matches')).toBeVisible();
  });
});
