import * as React from 'react';

/** What has the focus now. A menu closes with its items, so its trigger stands in for them. */
function currentOpener(): HTMLElement | null {
  if (typeof document === 'undefined') return null;
  const active = document.activeElement;
  const menu = active?.closest('[role="menu"]');
  const trigger = menu ? document.getElementById(menu.getAttribute('aria-labelledby') ?? '') : null;
  const opener = trigger ?? active;
  return opener instanceof HTMLElement && opener !== document.body ? opener : null;
}

/**
 * Gives the focus back to what had it when a dialog opened. Radix does so only for a dialog with a
 * trigger of its own; one opened by state leaves the focus on the page's body.
 *
 * Pass the result to the dialog content's `onCloseAutoFocus`.
 */
export function useReturnFocus(open: boolean): (event: Event) => void {
  // Read while rendering: once the dialog is on the page, a menu that opened it is gone and a field
  // with `autoFocus` inside it has the focus.
  const [opener, setOpener] = React.useState(() => (open ? currentOpener() : null));
  const [wasOpen, setWasOpen] = React.useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (open) setOpener(currentOpener());
  }

  return (event) => {
    event.preventDefault();
    if (opener?.isConnected) opener.focus();
  };
}
