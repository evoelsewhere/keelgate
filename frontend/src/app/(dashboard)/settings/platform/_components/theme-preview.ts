/**
 * Draws this page, for this person only, with the CSS of a theme that is not saved. The theme in use
 * is switched off meanwhile, so that what it sets does not show through.
 */
export function previewTheme(css: string): () => void {
  const current = [...document.querySelectorAll<HTMLStyleElement>('style[data-theme-css]')];
  const before = current.map((style) => style.media);
  for (const style of current) style.media = 'not all';
  const preview = document.createElement('style');
  preview.dataset.themePreview = '';
  preview.textContent = css;
  document.head.appendChild(preview);
  return () => {
    preview.remove();
    current.forEach((style, i) => {
      style.media = before[i] ?? '';
    });
  };
}

/** Hands the text to the browser as a file. */
export function downloadText(name: string, text: string): void {
  const url = URL.createObjectURL(new Blob([text], { type: 'application/yaml' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  link.click();
  URL.revokeObjectURL(url);
}
