/** @tier 1 — Zero keelgate domain knowledge. Draws MentionField's model into its editable element. */

import { cn } from '../../utils';
import { CARET_ANCHOR, editableText } from '../editable-text/editable-text';
import { TAG_CLASS, TAG_INVALID_CLASS } from './mention-chip';
import { tagText, type MentionFieldTag, type MentionFieldValue } from './mention-model';

const TAG_SLOT = 'mention-tag';
export const ICON_SLOT = 'mention-tag-icon';

const isTag = (node: Node): node is HTMLElement =>
  node.nodeType === 1 && (node as HTMLElement).getAttribute('data-slot') === TAG_SLOT;

const dom = editableText({
  isAtom: isTag,
  atomText: (tag) => tagText(tag.getAttribute('data-label') ?? ''),
});

export const { readSelection, offsetToPosition, positionToOffset, collapseAt } = dom;

function buildTag(doc: Document, tag: MentionFieldTag): HTMLElement {
  const el = doc.createElement('span');
  el.setAttribute('data-slot', TAG_SLOT);
  el.setAttribute('data-id', tag.id);
  el.setAttribute('data-label', tag.label);
  if (tag.icon) el.setAttribute('data-icon', tag.icon);
  el.setAttribute('contenteditable', 'false');
  const at = doc.createElement('span');
  at.textContent = '@';
  if (tag.icon) {
    const icon = doc.createElement('span');
    icon.setAttribute('data-slot', ICON_SLOT);
    icon.setAttribute('aria-hidden', 'true');
    icon.setAttribute('class', 'mr-1 inline-block align-[-1px]');
    el.append(icon);
    at.setAttribute('class', 'sr-only');
  }
  el.append(at, tag.label);
  markTag(el, tag.invalid);
  return el;
}

function markTag(el: Element, invalid: string | undefined): void {
  el.setAttribute('class', cn(TAG_CLASS, invalid && TAG_INVALID_CLASS));
  if (invalid) {
    el.setAttribute('data-invalid', 'true');
    el.setAttribute('title', invalid);
  } else {
    el.removeAttribute('data-invalid');
    el.removeAttribute('title');
  }
}

/** Redraws the whole field. Never call it during a composition: it would end the input method's word. */
export function paint(root: HTMLElement, value: MentionFieldValue): void {
  const doc = root.ownerDocument;
  const nodes: Node[] = [];
  let from = 0;
  // A tag has a text node on each side, so the caret and an input method always have one to stand in.
  const text = (slice: string) => doc.createTextNode(slice || CARET_ANCHOR);
  for (const tag of value.mentions) {
    nodes.push(text(value.text.slice(from, tag.start)), buildTag(doc, tag));
    from = tag.start + tagText(tag.label).length;
  }
  const rest = value.text.slice(from);
  // A final newline shows as a line only with something after it.
  if (rest.endsWith('\n')) nodes.push(doc.createTextNode(rest + CARET_ANCHOR));
  else if (rest || value.mentions.length > 0) nodes.push(text(rest));
  root.replaceChildren(...nodes);
}

/** Reads the field back. The browser keeps a last `<br>` in an emptied field, which is not a newline. */
export function readValue(root: HTMLElement, known: MentionFieldValue): MentionFieldValue {
  let text = '';
  const mentions: MentionFieldTag[] = [];
  const walk = (node: Node) => {
    if (isTag(node)) {
      const id = node.getAttribute('data-id') ?? '';
      const label = node.getAttribute('data-label') ?? '';
      const before = known.mentions.find((m) => m.id === id && m.label === label);
      mentions.push({ ...before, id, label, start: text.length });
      text += tagText(label);
    } else if (node.nodeType === 3 || node.nodeName === 'BR') {
      if (node.nodeName !== 'BR' || node.nextSibling) text += dom.textOf(node);
    } else {
      node.childNodes.forEach(walk);
    }
  };
  root.childNodes.forEach(walk);
  return { text, mentions };
}

/** Sets the marks of the tags without redrawing, so the caret stays. */
export function markTags(root: HTMLElement, value: MentionFieldValue): void {
  root.querySelectorAll(`[data-slot=${TAG_SLOT}]`).forEach((el, i) => {
    markTag(el, value.mentions[i]?.invalid);
  });
}

/** Puts the caret at a model offset, inside a text node where there is one. */
export function placeCaret(root: HTMLElement, offset: number): void {
  let position = offsetToPosition(root, offset);
  if (position.node === root) {
    const next = root.childNodes[position.offset];
    if (next?.nodeType === 3) {
      position = { node: next, offset: next.textContent?.startsWith(CARET_ANCHOR) ? 1 : 0 };
    }
  }
  collapseAt(root, position);
}
