/** Integration tests for the button that folds the sidebar to its icon rail and back. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useEffect } from 'react';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { PreferencesProvider, usePreferences } from '../_preferences/preferences-context';
import { mergeWithDefaults, type SidebarPreferences } from '../_preferences/preferences.schema';
import { SidebarFoldButton } from './sidebar-fold-button';
import { SidebarStateProvider, useSidebarState } from './sidebar-state';
import { Text } from '@keelgate/hades';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), prefetch: vi.fn() }),
}));

let latest: SidebarPreferences;
let originalMatchMedia: typeof window.matchMedia;

function setWide(wide: boolean) {
  window.matchMedia = ((query: string) => ({
    matches: query.includes('768px') ? true : wide,
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia;
}

function Probe() {
  const { preferences } = usePreferences();
  const { isOpen, mode } = useSidebarState();
  useEffect(() => {
    latest = preferences.sidebar;
  });
  return <Text>{`open:${isOpen} mode:${mode}`}</Text>;
}

function renderButton(saved: Partial<SidebarPreferences> = {}) {
  return renderWithProviders(
    <PreferencesProvider initialPreferences={mergeWithDefaults({ sidebar: saved })}>
      <SidebarStateProvider>
        <Probe />
        <SidebarFoldButton />
      </SidebarStateProvider>
    </PreferencesProvider>,
  );
}

beforeEach(() => {
  originalMatchMedia = window.matchMedia;
  setWide(true);
});

afterEach(() => {
  window.matchMedia = originalMatchMedia;
});

describe('SidebarFoldButton', () => {
  it('folds the sidebar to its rail and unfolds it again, and saves the choice', async () => {
    const user = userEvent.setup();
    renderButton();

    await user.click(screen.getByRole('button', { name: 'Collapse sidebar' }));
    expect(latest.collapsed).toBe(true);
    expect(screen.getByText(/mode:rail/)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Expand sidebar' }));
    expect(latest.collapsed).toBe(false);
    expect(screen.getByText(/mode:full/)).toBeInTheDocument();
  });

  it('starts folded for a viewer who left it folded', () => {
    renderButton({ collapsed: true });
    expect(screen.getByRole('button', { name: 'Expand sidebar' })).toBeInTheDocument();
  });

  it('opens the drawer from the rail on a tablet, where the sidebar cannot unfold', async () => {
    setWide(false);
    const user = userEvent.setup();
    renderButton();

    await user.click(screen.getByRole('button', { name: 'Open navigation' }));
    expect(screen.getByText(/open:true/)).toBeInTheDocument();
    expect(latest.collapsed).toBe(false);
  });
});
