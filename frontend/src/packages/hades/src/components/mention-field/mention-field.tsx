'use client';

/** @tier 1 — Zero keelgate domain knowledge. A message field where "@" searches for things and tags them. */

import * as React from 'react';
import { cn } from '../../utils';
import { BottomSheet } from '../bottom-sheet';
import { Combobox, ComboboxInput } from '../combobox';
import { Icon, type IconName } from '../icon';
import { Popover, PopoverAnchor, PopoverContent } from '../popover';
import {
  ICON_SLOT,
  markTags,
  paint,
  placeCaret,
  positionToOffset,
  readSelection,
  readValue,
  offsetToPosition,
} from './mention-dom';
import {
  MentionList,
  pickable,
  resultsText,
  type MentionItem,
  type MentionGroup,
  type MentionResults,
} from './mention-list';
import {
  findTrigger,
  splice,
  tagEndingAt,
  tagStartingAt,
  tagText,
  touchesTag,
  type MentionFieldTag,
  type MentionFieldValue,
} from './mention-model';

export type { MentionItem, MentionGroup } from './mention-list';

export interface MentionFieldProps {
  value: MentionFieldValue;
  /** Called on every edit, also while an input method composes a word. */
  onChange: (value: MentionFieldValue) => void;
  /** Answers what follows "@". Without it the field is plain text. Abort `signal` cancels it. */
  onSearch?: ((query: string, signal: AbortSignal) => Promise<MentionGroup[]>) | undefined;
  /** Offered a pasted text; an item turns it into a tag, and undo brings the text back. */
  onPasteText?: ((text: string, signal: AbortSignal) => Promise<MentionItem | null>) | undefined;
  /** Enter, when the list is closed. */
  onSubmit?: (() => void) | undefined;
  /** Off where there is no Shift+Enter, such as a touch keyboard: Enter then starts a line. */
  submitOnEnter?: boolean | undefined;
  'aria-label': string;
  /** Names the list and the phone's sheet. */
  listLabel?: string | undefined;
  placeholder?: string | undefined;
  disabled?: boolean | undefined;
  autoFocus?: boolean | undefined;
  minRows?: number | undefined;
  maxRows?: number | undefined;
  onFocus?: (() => void) | undefined;
  onBlur?: (() => void) | undefined;
  className?: never;
}

export interface MentionFieldHandle {
  focus: () => void;
  /** Opens the list at the caret, as typing "@" does. */
  openList: () => void;
}

interface Search {
  /** Offset of the "@". */
  at: number;
  query: string;
  /** Where the search ends in the text. */
  end: number;
}

interface Snapshot {
  value: MentionFieldValue;
  caret: number;
}

const NO_RESULTS: MentionResults = { query: null, groups: [], loading: false, failed: false };
const SEARCH_DELAY_MS = 200;
/** Keystrokes closer together than this are undone as one. */
const UNDO_GROUP_MS = 700;
const UNDO_LIMIT = 100;
const PHONE = '(max-width: 767px)';

function usePhone(): boolean {
  return React.useSyncExternalStore(
    (notify) => {
      const query = window.matchMedia?.(PHONE);
      query?.addEventListener?.('change', notify);
      return () => query?.removeEventListener?.('change', notify);
    },
    () => window.matchMedia?.(PHONE).matches ?? false,
    () => false,
  );
}

const sameValue = (a: MentionFieldValue, b: MentionFieldValue) =>
  a.text === b.text &&
  a.mentions.length === b.mentions.length &&
  a.mentions.every((tag, i) => {
    const other = b.mentions[i]!;
    return tag.id === other.id && tag.label === other.label && tag.start === other.start;
  });

const tagOf = (item: MentionItem): MentionFieldTag => ({
  id: item.id,
  label: item.label,
  icon: item.icon,
  start: 0,
});

/**
 * MentionField
 *
 * A message field. Typing "@" at the start of a word, or calling `openList`, searches through
 * `onSearch` and lists what it answers, in groups; a picked item becomes a tag in the text, which is
 * deleted, stepped over and undone as one thing. The value is the plain text, holding "@label" for
 * each tag, and where each tag stands.
 *
 * ```tsx
 * <MentionField
 *   aria-label="Message"
 *   value={value}
 *   onChange={setValue}
 *   onSearch={search}
 *   onSubmit={send}
 * />
 * ```
 *
 * The browser owns the text while a person types: the field only redraws for its own edits and for a
 * new `value`, and never during a composition, so input methods such as Telex and VNI keep every
 * letter. It has no frame of its own; put it in one.
 */
export const MentionField = React.forwardRef<MentionFieldHandle, MentionFieldProps>(
  (
    {
      value,
      onChange,
      onSearch,
      onPasteText,
      onSubmit,
      submitOnEnter = true,
      'aria-label': ariaLabel,
      listLabel = 'Tag',
      placeholder,
      disabled = false,
      autoFocus = false,
      minRows = 3,
      maxRows = 14,
      onFocus,
      onBlur,
    },
    ref,
  ) => {
    const editorRef = React.useRef<HTMLDivElement>(null);
    const spriteRef = React.useRef<HTMLSpanElement>(null);
    const listRef = React.useRef<HTMLDivElement>(null);
    const listId = React.useId();

    /** What the field shows. */
    const modelRef = React.useRef(value);
    const seenRef = React.useRef<MentionFieldValue | null>(null);
    const caretRef = React.useRef(value.text.length);
    const composingRef = React.useRef<Snapshot | null>(null);
    const historyRef = React.useRef({
      past: [] as Snapshot[],
      future: [] as Snapshot[],
      typedAt: 0,
    });
    /** The "@" whose list the person closed, so typing on does not open it again. */
    const dismissedRef = React.useRef<number | null>(null);
    /** What the `openList` call typed, an "@" and any space before it, taken back if nothing is picked. */
    const openedRef = React.useRef<{ from: number; at: number } | null>(null);
    const pasteRef = React.useRef<AbortController | null>(null);

    const phone = usePhone();
    const [search, setSearch] = React.useState<Search | null>(null);
    const [results, setResults] = React.useState<MentionResults>(NO_RESULTS);
    const [active, setActive] = React.useState('');
    // Drawn from the field, since a composition can hold text the parent has not rendered yet.
    const [empty, setEmpty] = React.useState(value.text === '');

    const fillIcons = React.useCallback(() => {
      editorRef.current?.querySelectorAll(`[data-slot=${ICON_SLOT}]:empty`).forEach((slot) => {
        const name = slot.parentElement?.getAttribute('data-icon');
        const icon = spriteRef.current?.querySelector(`[data-icon="${name}"] > *`);
        if (icon) slot.append(icon.cloneNode(true));
      });
    }, []);

    const draw = React.useCallback(
      (next: MentionFieldValue, caret: number | null) => {
        const root = editorRef.current;
        if (!root) return;
        paint(root, next);
        fillIcons();
        setEmpty(next.text === '');
        if (caret !== null) {
          caretRef.current = caret;
          placeCaret(root, caret);
        }
      },
      [fillIcons],
    );

    const record = React.useCallback((before: Snapshot, typed: boolean) => {
      const history = historyRef.current;
      const now = Date.now();
      if (!typed || now - history.typedAt > UNDO_GROUP_MS) {
        history.past.push(before);
        if (history.past.length > UNDO_LIMIT) history.past.shift();
      }
      history.future = [];
      history.typedAt = typed ? now : 0;
    }, []);

    /** An edit of the field's own: the model changes first, then the drawing. */
    const edit = React.useCallback(
      (next: MentionFieldValue, caret: number) => {
        record({ value: modelRef.current, caret: caretRef.current }, false);
        modelRef.current = next;
        draw(next, caret);
        onChange(next);
      },
      [draw, onChange, record],
    );

    const replace = React.useCallback(
      (start: number, end: number, insert: string, tags?: MentionFieldTag[]) => {
        const next = splice(modelRef.current, start, end, insert, tags);
        edit(next.value, next.caret);
      },
      [edit],
    );

    const selection = React.useCallback(() => {
      const root = editorRef.current;
      const found = root ? readSelection(root) : null;
      return found ?? { start: caretRef.current, end: caretRef.current };
    }, []);

    /** Follows the caret. Only typing opens the list; moving into an old "@word" does not. */
    const followCaret = React.useCallback(
      (typed: boolean) => {
        const root = editorRef.current;
        const found = root ? readSelection(root) : null;
        if (!found) return;
        caretRef.current = found.end;
        if (!onSearch) return;
        const model = modelRef.current;
        if (dismissedRef.current !== null && model.text[dismissedRef.current] !== '@') {
          dismissedRef.current = null;
        }
        const trigger = found.start === found.end ? findTrigger(model, found.end) : null;
        const next =
          trigger && trigger.at !== dismissedRef.current
            ? { at: trigger.at, query: trigger.query, end: found.end }
            : null;
        setSearch((current) => {
          if (!next) return null;
          if (!current && !typed) return null;
          return current?.at === next.at && current.query === next.query ? current : next;
        });
      },
      [onSearch],
    );

    // A new value from the parent is drawn, unless it is the field's own coming back.
    const adopt = React.useCallback(
      (next: MentionFieldValue) => {
        const root = editorRef.current;
        if (!root) return;
        if (seenRef.current !== null && sameValue(next, modelRef.current)) {
          modelRef.current = next;
          markTags(root, next);
          setEmpty(next.text === '');
          return;
        }
        const focused = root.ownerDocument.activeElement === root;
        modelRef.current = next;
        const caret = Math.min(caretRef.current, next.text.length);
        draw(next, focused ? caret : null);
        if (!focused) caretRef.current = next.text.length;
        historyRef.current = { past: [], future: [], typedAt: 0 };
        dismissedRef.current = null;
        setSearch(null);
      },
      [draw],
    );
    React.useLayoutEffect(() => {
      if (value === seenRef.current || composingRef.current) return;
      adopt(value);
      seenRef.current = value;
    });
    React.useLayoutEffect(fillIcons);

    React.useEffect(() => {
      const root = editorRef.current;
      if (!autoFocus || !root) return;
      root.focus();
      placeCaret(root, modelRef.current.text.length);
      caretRef.current = modelRef.current.text.length;
    }, [autoFocus]);
    React.useEffect(() => () => pasteRef.current?.abort(), []);

    // ── Search ──────────────────────────────────────────────────────────────

    const query = search?.query;
    React.useEffect(() => {
      if (query === undefined || !onSearch) {
        setResults(NO_RESULTS);
        return;
      }
      const controller = new AbortController();
      setResults((r) => ({ ...r, loading: true, failed: false }));
      const timer = setTimeout(
        () => {
          onSearch(query, controller.signal).then(
            (groups) => {
              if (controller.signal.aborted) return;
              setResults({ query, groups, loading: false, failed: false });
            },
            () => {
              if (controller.signal.aborted) return;
              setResults({ query, groups: [], loading: false, failed: true });
            },
          );
        },
        query ? SEARCH_DELAY_MS : 0,
      );
      return () => {
        clearTimeout(timer);
        controller.abort();
      };
    }, [query, onSearch]);

    React.useEffect(() => {
      const items = pickable(results.groups);
      setActive((current) =>
        items.some((i) => i.id === current) ? current : (items[0]?.id ?? ''),
      );
    }, [results.groups]);

    // Prose after a lone "@" finds nothing: the list steps out of the way.
    const nothing =
      results.query === query &&
      !results.failed &&
      results.groups.every((g) => g.items.length === 0 && !g.notice);
    const listOpen = !!search && !phone && !(nothing && /\s/.test(search.query));

    React.useEffect(() => {
      const root = editorRef.current;
      if (!root) return;
      if (!listOpen) {
        root.removeAttribute('aria-activedescendant');
        return;
      }
      // The list mounts its items a moment after it opens.
      const timer = setTimeout(() => {
        const item = Array.from(listRef.current?.querySelectorAll('[cmdk-item]') ?? []).find(
          (el) => el.getAttribute('data-value') === active,
        );
        if (!item) {
          root.removeAttribute('aria-activedescendant');
          return;
        }
        root.setAttribute('aria-activedescendant', item.id);
        item.scrollIntoView?.({ block: 'nearest' });
      });
      return () => clearTimeout(timer);
    }, [active, listOpen, results.groups]);

    const focusAt = React.useCallback((offset: number) => {
      // After the sheet has given the focus back.
      setTimeout(() => {
        const root = editorRef.current;
        if (!root) return;
        root.focus();
        placeCaret(root, offset);
        caretRef.current = offset;
      });
    }, []);

    const dismiss = () => {
      if (!search) return;
      setSearch(null);
      const opened = openedRef.current;
      if (opened?.at === search.at && !search.query) {
        replace(opened.from, search.at + 1, '');
        if (phone) focusAt(opened.from);
      } else {
        dismissedRef.current = search.at;
        if (phone) focusAt(search.end);
      }
      openedRef.current = null;
    };

    const pick = (item: MentionItem) => {
      if (!search || item.unavailable) return;
      const end = phone ? search.end : Math.max(selection().end, search.at + 1);
      const spaced = modelRef.current.text[end] === ' ';
      const tagged = tagText(item.label);
      replace(search.at, end, spaced ? tagged : `${tagged} `, [tagOf(item)]);
      const caret = search.at + tagged.length + 1;
      if (spaced) {
        caretRef.current = caret;
        if (editorRef.current) placeCaret(editorRef.current, caret);
      }
      openedRef.current = null;
      setSearch(null);
      if (phone) focusAt(caret);
    };

    React.useImperativeHandle(ref, () => ({
      focus: () => editorRef.current?.focus(),
      openList: () => {
        const root = editorRef.current;
        if (!root || disabled || !onSearch) return;
        root.focus();
        const at = Math.min(caretRef.current, modelRef.current.text.length);
        const before = modelRef.current.text[at - 1];
        const lead = before === undefined || /\s/.test(before) ? '' : ' ';
        replace(at, at, `${lead}@`);
        openedRef.current = { from: at, at: at + lead.length };
        dismissedRef.current = null;
        setSearch({ at: at + lead.length, query: '', end: at + lead.length + 1 });
      },
    }));

    // ── Typing ──────────────────────────────────────────────────────────────

    /** Reads what the browser did to the field. */
    const readInput = () => {
      const root = editorRef.current;
      if (!root || disabled) return;
      const next = readValue(root, modelRef.current);
      const composing = composingRef.current !== null;
      if (!sameValue(next, modelRef.current)) {
        if (!composing) record({ value: modelRef.current, caret: caretRef.current }, true);
        modelRef.current = next;
        setEmpty(next.text === '');
        onChange(next);
        // A tag keeps a text node on each side; one the browser removed is put back.
        const bare = Array.from(root.querySelectorAll('[data-slot=mention-tag]')).some(
          (tag) => tag.previousSibling?.nodeType !== 3 || tag.nextSibling?.nodeType !== 3,
        );
        if (bare && !composing) draw(next, selection().end);
      }
      followCaret(true);
    };

    const endComposition = () => {
      const before = composingRef.current;
      composingRef.current = null;
      if (!before) return;
      const root = editorRef.current;
      if (!root) return;
      const next = readValue(root, modelRef.current);
      if (!sameValue(next, before.value)) record(before, true);
      if (!sameValue(next, modelRef.current)) {
        modelRef.current = next;
        setEmpty(next.text === '');
        onChange(next);
      }
      followCaret(true);
    };

    const travel = (back: boolean) => {
      const history = historyRef.current;
      const snapshot = (back ? history.past : history.future).pop();
      if (!snapshot) return;
      (back ? history.future : history.past).push({
        value: modelRef.current,
        caret: caretRef.current,
      });
      history.typedAt = 0;
      modelRef.current = snapshot.value;
      draw(snapshot.value, snapshot.caret);
      onChange(snapshot.value);
      setSearch(null);
    };

    /** Deletes where the browser would cut into a tag; true when it did. */
    const deleteTags = (forward: boolean): boolean => {
      const { start, end } = selection();
      const model = modelRef.current;
      if (start !== end) {
        if (!touchesTag(model, start, end)) return false;
        replace(start, end, '');
        return true;
      }
      const tag = forward ? tagStartingAt(model, start) : tagEndingAt(model, start);
      if (!tag) return false;
      replace(tag.start, tag.start + tagText(tag.label).length, '');
      return true;
    };

    const breakLine = () => {
      const { start, end } = selection();
      replace(start, end, '\n');
      setSearch(null);
    };

    const stepOverTag = (forward: boolean, extend: boolean): boolean => {
      const root = editorRef.current;
      const native = root?.ownerDocument.defaultView?.getSelection();
      if (!root || !native?.focusNode || !root.contains(native.focusNode)) return false;
      const focus = positionToOffset(root, native.focusNode, native.focusOffset);
      const tag = forward
        ? tagStartingAt(modelRef.current, focus)
        : tagEndingAt(modelRef.current, focus);
      if (!tag) return false;
      const to = forward ? focus + tagText(tag.label).length : tag.start;
      if (extend) {
        const { node, offset } = offsetToPosition(root, to);
        native.extend(node, offset);
      } else {
        placeCaret(root, to);
      }
      caretRef.current = to;
      return true;
    };

    const move = (step: number) => {
      const items = pickable(results.groups);
      if (items.length === 0) return;
      const at = items.findIndex((i) => i.id === active);
      setActive(items[(at + step + items.length) % items.length]!.id);
    };

    const handleKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
      // An input method's own keys: Enter there ends a word, it sends nothing.
      if (disabled || event.nativeEvent.isComposing || event.keyCode === 229) return;
      const { key, shiftKey, ctrlKey, metaKey, altKey } = event;
      const command = (ctrlKey || metaKey) && !altKey;

      if (listOpen) {
        if (key === 'Escape') {
          event.preventDefault();
          event.stopPropagation();
          dismiss();
          return;
        }
        if (key === 'ArrowDown' || key === 'ArrowUp') {
          event.preventDefault();
          move(key === 'ArrowDown' ? 1 : -1);
          return;
        }
        if ((key === 'Enter' && !shiftKey) || (key === 'Tab' && !shiftKey)) {
          const item = pickable(results.groups).find((i) => i.id === active);
          if (item && results.query === search?.query) {
            event.preventDefault();
            pick(item);
            return;
          }
          // The answer for what was typed is still on its way.
          if (key === 'Enter' && results.query !== search?.query) {
            event.preventDefault();
            return;
          }
        }
      }

      if (command && key.toLowerCase() === 'z') {
        event.preventDefault();
        travel(!shiftKey);
      } else if (command && key.toLowerCase() === 'y') {
        event.preventDefault();
        travel(false);
      } else if (key === 'Enter') {
        event.preventDefault();
        if (shiftKey || !submitOnEnter) breakLine();
        else onSubmit?.();
      } else if (key === 'Backspace' || key === 'Delete') {
        // Plain deletes stay the browser's: input methods such as Unikey type by deleting.
        if (deleteTags(key === 'Delete')) event.preventDefault();
      } else if ((key === 'ArrowLeft' || key === 'ArrowRight') && !command && !altKey) {
        if (stepOverTag(key === 'ArrowRight', shiftKey)) {
          event.preventDefault();
          followCaret(false);
        }
      }
    };

    // Touch keyboards say what they do here and not in their key events.
    const handlersRef = React.useRef({ deleteTags, breakLine, travel });
    React.useEffect(() => {
      handlersRef.current = { deleteTags, breakLine, travel };
    });
    React.useEffect(() => {
      const root = editorRef.current;
      if (!root) return;
      const beforeInput = (event: InputEvent) => {
        if (event.isComposing) return;
        const type = event.inputType;
        const does = handlersRef.current;
        if (type === 'insertParagraph' || type === 'insertLineBreak') does.breakLine();
        else if (type === 'historyUndo') does.travel(true);
        else if (type === 'historyRedo') does.travel(false);
        else if (type === 'deleteContentBackward' || type === 'deleteContentForward') {
          if (!does.deleteTags(type === 'deleteContentForward')) return;
        } else if (!type.startsWith('format')) return;
        event.preventDefault();
      };
      root.addEventListener('beforeinput', beforeInput);
      return () => root.removeEventListener('beforeinput', beforeInput);
    }, []);

    const handlePaste = (event: React.ClipboardEvent<HTMLDivElement>) => {
      event.preventDefault();
      if (disabled) return;
      const text = (event.clipboardData?.getData('text/plain') ?? '').replace(/\r\n?/g, '\n');
      if (!text) return;
      const { start, end } = selection();
      replace(start, end, text);
      setSearch(null);
      const pasted = text.trim();
      if (!onPasteText || !pasted) return;
      const at = caretRef.current - text.length + text.indexOf(pasted);
      pasteRef.current?.abort();
      const controller = new AbortController();
      pasteRef.current = controller;
      onPasteText(pasted, controller.signal).then(
        (item) => {
          const model = modelRef.current;
          const stop = at + pasted.length;
          // The person may have edited it away, or be in the middle of a word.
          if (!item || controller.signal.aborted || composingRef.current) return;
          if (model.text.slice(at, stop) !== pasted || touchesTag(model, at, stop)) return;
          const caret = selection().end;
          const next = splice(model, at, stop, tagText(item.label), [tagOf(item)]);
          const grew = next.value.text.length - model.text.length;
          edit(next.value, caret >= stop ? caret + grew : Math.min(caret, at));
        },
        () => {},
      );
    };

    const copy = (event: React.ClipboardEvent<HTMLDivElement>, cut: boolean) => {
      const { start, end } = selection();
      if (start === end) return;
      event.preventDefault();
      event.clipboardData.setData('text/plain', modelRef.current.text.slice(start, end));
      if (cut && !disabled) replace(start, end, '');
    };

    // The list stands at the "@", not at the caret, so it does not slide while a person types.
    const atRef = React.useRef(0);
    React.useLayoutEffect(() => {
      atRef.current = search?.at ?? 0;
    }, [search?.at]);
    const anchor = React.useRef({
      getBoundingClientRect: (): DOMRect => {
        const root = editorRef.current;
        if (!root) return new DOMRect();
        try {
          const range = root.ownerDocument.createRange();
          const { node, offset } = offsetToPosition(root, atRef.current);
          range.setStart(node, offset);
          range.collapse(true);
          const rect = range.getClientRects()[0];
          if (rect) return rect;
        } catch {
          // No layout to measure: the field itself will do.
        }
        return root.getBoundingClientRect();
      },
    });

    const icons = new Set<IconName>();
    for (const tag of value.mentions) if (tag.icon) icons.add(tag.icon);
    for (const group of results.groups) {
      for (const item of group.items) if (item.icon) icons.add(item.icon);
    }

    const status = search ? resultsText(results) : '';

    return (
      <div data-slot="mention-field" className="relative w-full min-w-0">
        {empty && placeholder ? (
          <span
            aria-hidden="true"
            data-slot="mention-field-placeholder"
            className={cn(
              'pointer-events-none absolute inset-x-0 top-0 text-base leading-[1.6] text-subtle md:text-sm',
              minRows <= 1 && 'truncate',
            )}
          >
            {placeholder}
          </span>
        ) : null}
        <div
          ref={editorRef}
          role="textbox"
          aria-multiline="true"
          aria-label={ariaLabel}
          aria-placeholder={placeholder}
          aria-disabled={disabled || undefined}
          aria-autocomplete={onSearch ? 'list' : undefined}
          aria-haspopup={onSearch ? 'listbox' : undefined}
          aria-controls={listOpen ? listId : undefined}
          data-slot="mention-field-editor"
          contentEditable={!disabled}
          suppressContentEditableWarning
          tabIndex={disabled ? -1 : 0}
          style={{ minHeight: `${minRows * 1.6}em`, maxHeight: `${maxRows * 1.6}em` }}
          className={cn(
            'w-full overflow-y-auto whitespace-pre-wrap break-words text-base leading-[1.6] text-foreground md:text-sm',
            'caret-accent focus-visible:outline-none',
            disabled && 'cursor-not-allowed opacity-40',
          )}
          onInput={readInput}
          onCompositionStart={() => {
            composingRef.current = { value: modelRef.current, caret: caretRef.current };
          }}
          onCompositionEnd={endComposition}
          onKeyDown={handleKeyDown}
          onKeyUp={(event) => {
            if (!event.nativeEvent.isComposing && event.key.startsWith('Arrow')) followCaret(false);
            else if (!composingRef.current) caretRef.current = selection().end;
          }}
          onMouseUp={() => followCaret(false)}
          onPaste={handlePaste}
          onCopy={(event) => copy(event, false)}
          onCut={(event) => copy(event, true)}
          onDragStart={(event) => event.preventDefault()}
          onDrop={(event) => {
            event.preventDefault();
            const text = event.dataTransfer?.getData('text/plain');
            const { start, end } = selection();
            if (text && !disabled) replace(start, end, text);
          }}
          onFocus={onFocus}
          onBlur={(event) => {
            if (composingRef.current) endComposition();
            const to = event.relatedTarget as Node | null;
            if (!phone && !listRef.current?.contains(to)) setSearch(null);
            onBlur?.();
          }}
        />

        <span aria-live="polite" aria-atomic="true" className="sr-only">
          {status}
        </span>
        <span ref={spriteRef} hidden aria-hidden="true">
          {Array.from(icons, (name) => (
            <span key={name} data-icon={name}>
              <Icon name={name} size="2xs" color="muted" />
            </span>
          ))}
        </span>

        {!phone && (
          <Popover
            open={listOpen}
            onOpenChange={(open) => {
              if (!open) dismiss();
            }}
          >
            <PopoverAnchor virtualRef={anchor} />
            <PopoverContent
              wide
              align="start"
              collisionPadding={8}
              onOpenAutoFocus={(e) => e.preventDefault()}
              onCloseAutoFocus={(e) => e.preventDefault()}
              // The focus stays in the field while the pointer picks.
              onMouseDown={(e) => e.preventDefault()}
              onInteractOutside={(e) => {
                if (editorRef.current?.contains(e.target as Node)) e.preventDefault();
              }}
            >
              <Combobox
                label={listLabel}
                shouldFilter={false}
                value={active}
                onValueChange={setActive}
              >
                <MentionList
                  ref={listRef}
                  id={listId}
                  label={listLabel}
                  results={results}
                  onPick={pick}
                />
              </Combobox>
            </PopoverContent>
          </Popover>
        )}
        {phone && (
          <BottomSheet
            open={!!search}
            onOpenChange={(open) => {
              if (!open) dismiss();
            }}
            title={listLabel}
          >
            <div className="flex flex-col gap-1 px-3 pb-2 pt-8">
              <Combobox
                label={listLabel}
                shouldFilter={false}
                value={active}
                onValueChange={setActive}
              >
                <ComboboxInput
                  autoFocus
                  placeholder="Search"
                  value={search?.query ?? ''}
                  onValueChange={(next) =>
                    setSearch((current) => current && { ...current, query: next })
                  }
                />
                <MentionList ref={listRef} label={listLabel} results={results} onPick={pick} />
              </Combobox>
            </div>
          </BottomSheet>
        )}
      </div>
    );
  },
);
MentionField.displayName = 'MentionField';
