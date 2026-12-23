/**
 * The ways out of the console to GitHub. Both refuse an address that is not https, except one on
 * this computer, where a test install runs its stand-in for GitHub.
 */

function isAllowed(address: string): boolean {
  if (!URL.canParse(address)) return false;
  const { protocol, hostname } = new URL(address);
  if (protocol === 'https:') return true;
  return (
    protocol === 'http:' &&
    (hostname === 'localhost' || hostname === '127.0.0.1' || hostname.endsWith('.localhost'))
  );
}

/** Goes to the address in this tab. False when the address is refused. */
export function leaveTo(address: string): boolean {
  if (!isAllowed(address)) return false;
  window.location.assign(address);
  return true;
}

/**
 * Posts the App manifest to GitHub in this tab: GitHub takes it only as a form. False when the
 * address is refused.
 */
export function postManifest(address: string, manifest: string): boolean {
  if (!isAllowed(address)) return false;
  const form = document.createElement('form');
  form.method = 'post';
  form.action = address;
  const field = document.createElement('input');
  field.type = 'hidden';
  field.name = 'manifest';
  field.value = manifest;
  form.appendChild(field);
  document.body.appendChild(form);
  form.submit();
  form.remove();
  return true;
}
