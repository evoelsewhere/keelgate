/**
 * @tier 2 — Storybook helper (no keelgate domain knowledge). Used by the page stories of agents,
 * runs, environments, events, skills and chat.
 *
 * The two device sizes the portal is checked at besides the desktop, as a story's `globals`: spread
 * `PHONE` or `TABLET` into a story to open it in a frame of that width, so the layout and
 * `matchMedia` follow it. The toolbar's viewport menu lists both.
 */
export const STORY_VIEWPORTS = {
  options: {
    phone: { name: 'Phone · 360', styles: { width: '360px', height: '780px' }, type: 'mobile' },
    tablet: { name: 'Tablet · 768', styles: { width: '768px', height: '1024px' }, type: 'tablet' },
  },
} as const;

export const PHONE = {
  parameters: { viewport: STORY_VIEWPORTS },
  globals: { viewport: { value: 'phone', isRotated: false } },
} as const;

export const TABLET = {
  parameters: { viewport: STORY_VIEWPORTS },
  globals: { viewport: { value: 'tablet', isRotated: false } },
} as const;
