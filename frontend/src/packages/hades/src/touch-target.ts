/**
 * Touch targets. A control is at least 40 px on a device whose main pointer is a finger
 * (`pointer: coarse`), and keeps its dense desktop size under a mouse.
 *
 * Full class strings: Tailwind's scanner reads them from here.
 */

/** The control itself grows to 40 px high. For buttons, fields, tabs and menu rows. */
export const TOUCH_HEIGHT = 'pointer-coarse:min-h-10';

/** The control grows to a 40 px square. For icon-only buttons. */
export const TOUCH_SQUARE = 'pointer-coarse:min-h-10 pointer-coarse:min-w-10';

/**
 * The control keeps its drawn size and an invisible margin around it takes the tap, for one that
 * sits in a line of text or a table header, where growing it would push the line apart. It adds
 * 12 px on each side, for a 16 to 20 px control. Neighbours closer than that share the margin.
 */
export const TOUCH_MARGIN =
  "relative pointer-coarse:before:absolute pointer-coarse:before:-inset-3 pointer-coarse:before:content-['']";

/** As `TOUCH_MARGIN`, above and below only, for a control as wide as its own label. */
export const TOUCH_MARGIN_Y =
  "relative pointer-coarse:before:absolute pointer-coarse:before:-inset-y-[0.8rem] pointer-coarse:before:inset-x-0 pointer-coarse:before:content-['']";

/**
 * For a link in a line of text: 24px to touch with a finger, without moving anything. Smaller than
 * the margins above, so that a link does not take the taps of the line above or below.
 */
export const TOUCH_LINE_Y =
  "pointer-coarse:relative pointer-coarse:before:absolute pointer-coarse:before:-inset-y-1 pointer-coarse:before:inset-x-0 pointer-coarse:before:content-['']";
