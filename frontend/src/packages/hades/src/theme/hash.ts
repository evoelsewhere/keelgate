/**
 * SHA-256 of the document text, as hex. Logged at startup to tell instances' themes apart. Empty in a
 * page opened over http, where the browser has no `crypto.subtle` and the theme is still checked.
 */

const encoder = new TextEncoder();

export async function themeHash(documentText: string): Promise<string> {
  // The types say it is always there.
  const subtle = globalThis.crypto.subtle as SubtleCrypto | undefined;
  if (!subtle) return '';
  const digest = await subtle.digest('SHA-256', encoder.encode(documentText));
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, '0')).join('');
}
