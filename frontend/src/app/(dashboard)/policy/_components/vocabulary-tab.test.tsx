/** Unit tests for the Vocabulary page: one table under resource rows, and rows where it cannot fit. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { VocabularyTab } from './vocabulary-tab';
import { VOCABULARY } from './policy-mock-data';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh }) }));

/** jsdom has no layout, so the test says whether a table fits. */
function setViewport(wide: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) =>
      ({
        matches: wide,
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

const page = (scopes = VOCABULARY, error: string | null = null) =>
  renderWithProviders(<VocabularyTab initialScopes={scopes} initialError={error} />);

const resources = [...new Set(VOCABULARY.map((s) => s.resource_type))].sort();
const headings = () => screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent);
const search = (value: string) =>
  fireEvent.change(screen.getByPlaceholderText('Search scopes…'), {
    target: { value },
  });

afterEach(() => vi.restoreAllMocks());

describe.each([
  ['as one table', true],
  ['as rows', false],
])('Vocabulary %s', (_, wide) => {
  const open = (scopes = VOCABULARY) => {
    setViewport(wide);
    page(scopes);
  };

  it('lists every scope in full under its resource, with where it is used as words', () => {
    open();
    expect(screen.queryAllByRole('table')).toHaveLength(wide ? 1 : 0);
    expect(headings()).toEqual(resources);
    const scope = VOCABULARY.find((s) => s.grant_count > 0 && s.role_count > 0)!;
    expect(screen.getByText(scope.scope)).toBeVisible();
    expect(screen.getByRole('button', { name: `Copy ${scope.scope}` })).toBeVisible();
    expect(screen.getAllByText(/^\d+ grants?, \d+ roles?$/).length).toBeGreaterThan(0);
  });

  it('keeps only the resources a search or a filter finds', () => {
    open();
    fireEvent.click(screen.getByRole('button', { name: /^mcp/ }));
    expect(headings()).toEqual(['mcp']);
    search('zzz-nothing');
    // The empty notice has a heading of its own; no resource is left.
    expect(screen.queryByRole('heading', { name: 'mcp' })).toBeNull();
    expect(screen.getByText('No scopes match')).toBeVisible();
  });

  it('says "Not used" for a scope no grant or role holds', () => {
    open([{ ...VOCABULARY[0]!, grant_count: 0, role_count: 0 }]);
    expect(screen.getByText('Not used')).toBeVisible();
  });
});

describe('Vocabulary states', () => {
  it('says so when no service has declared a scope', () => {
    page([]);
    expect(screen.getByText('No scopes yet')).toBeVisible();
  });

  it('says it did not load, and reads it again', () => {
    page([], 'policy-service unavailable (503)');
    expect(screen.getByRole('alert')).toHaveTextContent('Vocabulary did not load');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refresh).toHaveBeenCalled();
  });
});
