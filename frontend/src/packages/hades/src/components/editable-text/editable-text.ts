/** @tier 1 — Zero keelgate domain knowledge. Maps between a plain string and an editable DOM that draws parts of it as atoms. */

/**
 * The string and caret are the model, the DOM is a drawing of it. An atom is one element a person cannot
 * edit inside: it stands for a fixed piece of the string, and the caret only rests before or after it.
 */

/** A DOM caret position: a container node and an offset inside it. */
export interface DomPosition {
  node: Node;
  offset: number;
}

export interface EditableSelection {
  start: number;
  end: number;
}

/** What makes an element an atom, and the text it stands for. */
export interface AtomKind {
  isAtom: (node: Node) => node is HTMLElement;
  atomText: (atom: HTMLElement) => string;
}

/**
 * Zero-width space used as a caret anchor. A contenteditable=false element with
 * nothing after it is unreachable by arrow keys: the browser has no caret
 * position to give. An editor keeps an anchor text node around edge atoms; it
 * is invisible, holds the caret, and never enters the model.
 */
export const CARET_ANCHOR = '\u200B';

export function stripAnchors(text: string): string {
  return text.split(CARET_ANCHOR).join('');
}

function isTextNode(node: Node): node is Text {
  return node.nodeType === 3;
}

export function editableText({ isAtom, atomText }: AtomKind) {
  /** Text nodes count verbatim, atoms by their text, and a `<br>` is a newline. */
  function textOf(node: Node): string {
    if (isTextNode(node)) return stripAnchors(node.nodeValue ?? '');
    if (isAtom(node)) return atomText(node);
    if (node.nodeName === 'BR') return '\n';
    let out = '';
    node.childNodes.forEach((child) => {
      out += textOf(child);
    });
    return out;
  }

  function read(root: Node): string {
    let out = '';
    root.childNodes.forEach((child) => {
      out += textOf(child);
    });
    return out;
  }

  /** Model length of everything before `node`, walking up to `root`. */
  function offsetBefore(root: Node, node: Node): number {
    let acc = 0;
    let cursor: Node | null = node;
    while (cursor && cursor !== root) {
      let sibling = cursor.previousSibling;
      while (sibling) {
        acc += textOf(sibling).length;
        sibling = sibling.previousSibling;
      }
      cursor = cursor.parentNode;
    }
    return acc;
  }

  /** The atom containing `node`, if `node` sits at or inside one. */
  function enclosingAtom(root: Node, node: Node): HTMLElement | null {
    let cursor: Node | null = node;
    while (cursor && cursor !== root) {
      if (isAtom(cursor)) return cursor;
      cursor = cursor.parentNode;
    }
    return null;
  }

  /** Positions at or inside an atom snap to one of its edges. */
  function positionToOffset(root: Node, node: Node | null, offset: number): number {
    if (!node) return 0;

    const atom = enclosingAtom(root, node);
    if (atom) {
      const base = offsetBefore(root, atom);
      const atStart = node === atom && offset === 0;
      return atStart ? base : base + textOf(atom).length;
    }

    if (isTextNode(node)) {
      // An anchor occupies a DOM position but zero model width.
      const raw = node.nodeValue ?? '';
      const before = stripAnchors(raw.slice(0, Math.max(0, Math.min(offset, raw.length))));
      return offsetBefore(root, node) + before.length;
    }

    let acc = offsetBefore(root, node);
    const children = node.childNodes;
    const upto = Math.max(0, Math.min(offset, children.length));
    for (const child of Array.from(children).slice(0, upto)) acc += textOf(child).length;
    return acc;
  }

  /** Boundaries next to an atom resolve to a position in its parent, never into its own text. */
  function offsetToPosition(root: Node, offset: number): DomPosition {
    const target = Math.max(0, offset);
    let acc = 0;
    const children = Array.from(root.childNodes);

    for (const [i, child] of children.entries()) {
      const len = textOf(child).length;

      if (isTextNode(child)) {
        if (target <= acc + len) return { node: child, offset: Math.max(0, target - acc) };
      } else if (isAtom(child) || child.nodeName === 'BR') {
        if (target <= acc) return { node: root, offset: i };
        if (target < acc + len) {
          return { node: root, offset: target - acc <= len / 2 ? i : i + 1 };
        }
        if (target === acc + len) return { node: root, offset: i + 1 };
      } else {
        if (target < acc + len) return offsetToPosition(child, target - acc);
        if (target === acc + len) return { node: root, offset: i + 1 };
      }

      acc += len;
    }

    return { node: root, offset: children.length };
  }

  /**
   * The current selection as model offsets, or null when there is no usable
   * selection. Returns null rather than guessing so callers can decline to
   * intercept a key they cannot place.
   */
  function readSelection(root: HTMLElement): EditableSelection | null {
    const view = root.ownerDocument?.defaultView;
    const selection = view?.getSelection?.();
    if (!selection || selection.rangeCount === 0) return null;
    const { anchorNode, anchorOffset, focusNode, focusOffset } = selection;
    if (!anchorNode || !focusNode) return null;
    if (!root.contains(anchorNode) || !root.contains(focusNode)) return null;
    const a = positionToOffset(root, anchorNode, anchorOffset);
    const b = positionToOffset(root, focusNode, focusOffset);
    return { start: Math.min(a, b), end: Math.max(a, b) };
  }

  /** Puts the caret at a DOM position. Best-effort: no-op where unsupported. */
  function collapseAt(root: HTMLElement, position: DomPosition): void {
    const doc = root.ownerDocument;
    const selection = doc?.defaultView?.getSelection?.();
    if (!selection || typeof doc?.createRange !== 'function') return;
    try {
      const range = doc.createRange();
      range.setStart(position.node, position.offset);
      range.collapse(true);
      selection.removeAllRanges();
      selection.addRange(range);
    } catch {
      // happy-dom and some browsers reject positions in a just-replaced tree.
      // A missing caret is recoverable; a thrown error inside an input handler
      // is not.
    }
  }

  function placeCaret(root: HTMLElement, offset: number): void {
    collapseAt(root, offsetToPosition(root, offset));
  }

  return {
    textOf,
    read,
    positionToOffset,
    offsetToPosition,
    readSelection,
    collapseAt,
    placeCaret,
  };
}
