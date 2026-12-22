'use client';

/**
 * @tier 3 — triggers-scoped. The button size for a primary control: the compact size a desktop
 * pointer is happy with, or `lg` (40px) on a narrow screen, where the same control is a touch
 * target. Hades has no coarse-pointer sizing of its own yet.
 */
import { useIsDesktop } from '@keelgate/components';

export type DesktopControlSize = 'xs' | 'sm' | 'md';

export function useControlSize(desktop: DesktopControlSize = 'sm'): DesktopControlSize | 'lg' {
  return useIsDesktop() ? desktop : 'lg';
}
