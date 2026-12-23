import { describe, it, expect } from 'vitest';
import { screen } from '@testing-library/react';
import { Button } from '@keelgate/hades';
import { renderWithProviders } from '@keelgate/test-utils';
import { PreferencesProvider } from '../_preferences/preferences-context';
import { mergeWithDefaults } from '../_preferences/preferences.schema';
import { SidebarBrandHeader } from './sidebar-brand-header';
import { SidebarStateProvider } from './sidebar-state';

describe('SidebarBrandHeader', () => {
  it('renders the keelgate logo', () => {
    renderWithProviders(<SidebarBrandHeader />);
    expect(screen.getByRole('img', { name: 'Keelgate' })).toBeInTheDocument();
  });

  it('leaves the version badge to the page header', () => {
    renderWithProviders(<SidebarBrandHeader />);
    expect(screen.queryByText('dev')).not.toBeInTheDocument();
  });

  it('has the button that folds the sidebar at its right, and nothing else', () => {
    renderWithProviders(<SidebarBrandHeader />);
    expect(screen.getAllByRole('button')).toHaveLength(1);
    expect(screen.getByRole('button', { name: 'Collapse sidebar' })).toBeInTheDocument();
  });

  it('has no trailing control in the drawer unless it is given one', () => {
    renderWithProviders(<SidebarBrandHeader variant="drawer" />);
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('renders the action slot when provided (used by the mobile drawer for its close button)', () => {
    renderWithProviders(<SidebarBrandHeader variant="drawer" action={<Button>Close</Button>} />);
    expect(screen.getByRole('button', { name: 'Close' })).toBeInTheDocument();
  });
});

describe('SidebarBrandHeader in the icon rail', () => {
  it('keeps the logo, clipped to its mark, when the sidebar is folded', () => {
    renderWithProviders(
      <PreferencesProvider initialPreferences={mergeWithDefaults({ sidebar: { collapsed: true } })}>
        <SidebarStateProvider>
          <SidebarBrandHeader />
        </SidebarStateProvider>
      </PreferencesProvider>,
    );
    expect(screen.getByRole('img', { name: 'Keelgate' })).toBeInTheDocument();
  });
});
