'use client';

import { BrandLogo, Stack } from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { ReactNode } from 'react';
import { SidebarFoldButton } from './sidebar-fold-button';
import { useSidebarState } from './sidebar-state';

/**
 * Brand header shown in the sidebar header slot on desktop and reused inside
 * the mobile drawer. `action` renders an optional trailing control. The mobile
 * drawer passes its close button here so the brand markup lives in one place.
 * The logo and product name come from the effective brand.
 *
 * One line: the lockup, and at the right the button that folds the sidebar (or the drawer's `action`).
 * In the icon rail the lockup gives way to the brand's mark, which fills the rail; the button then
 * stands right beside it, at the start of the top bar (`DashboardHeader`).
 */
export function SidebarBrandHeader({
  action,
  variant = 'fixed',
}: { action?: ReactNode; variant?: 'fixed' | 'drawer' } = {}) {
  const brand = useBrand();
  const { mode } = useSidebarState();
  const rail = variant === 'fixed' && mode === 'rail';
  // The rail shows the brand's mark: the theme's favicon, or the keelgate icon (`app/icon.svg`).
  const logo = rail ? (
    <BrandLogo
      dark={brand.favicon?.dark ?? '/icon.svg'}
      light={brand.favicon?.light ?? '/icon.svg'}
      size={28}
      title={brand.productName}
    />
  ) : (
    <BrandLogo
      dark={brand.logo.dark}
      light={brand.logo.light}
      size={26}
      title={brand.productName}
    />
  );

  // height="full" fills the sidebarHeader slot in PageLayout, which matches the page header height
  // so both bottom hairlines sit on the same pixel row. The lockup sits at the left, in line with
  // the nav rows; in the rail only its mark shows, centred in the 56 px column.
  return (
    <Stack
      direction="horizontal"
      align="center"
      justify={rail ? 'center' : 'between'}
      height="full"
      paddingInline={rail ? 'none' : 'comfortable'}
    >
      {logo}
      {action ?? (variant === 'fixed' && !rail ? <SidebarFoldButton /> : null)}
    </Stack>
  );
}
