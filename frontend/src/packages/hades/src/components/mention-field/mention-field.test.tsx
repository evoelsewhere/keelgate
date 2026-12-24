import * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { MentionField, type MentionFieldHandle, type MentionGroup } from './mention-field';
import { EMPTY_MENTION_VALUE, type MentionFieldValue } from './mention-model';

const GROUPS: MentionGroup[] = [
  {
    id: 'skill',
    heading: 'Skills',
    items: [{ id: 'skill:cr', label: 'code-review', icon: 'file-code', detail: 'platform' }],
  },
  {
    id: 'tool',
    heading: 'Tools',
    items: [
      { id: 'tool:jira', label: 'jira', unavailable: 'This agent has no access' },
      { id: 'tool:slack', label: 'slack' },
    ],
  },
];

const search = vi.fn<(query: string, signal: AbortSignal) => Promise<MentionGroup[]>>();
const submit = vi.fn();
let last: MentionFieldValue;

function Field({
  initial = EMPTY_MENTION_VALUE,
  handle,
  ...props
}: Partial<React.ComponentProps<typeof MentionField>> & {
  initial?: MentionFieldValue;
  handle?: React.Ref<MentionFieldHandle>;
}) {
  const [value, setValue] = React.useState(initial);
  return (
    <MentionField
      ref={handle}
      aria-label="Message"
      value={value}
      onChange={(next) => {
        last = next;
        setValue(next);
      }}
      onSearch={search}
      onSubmit={submit}
      {...props}
    />
  );
}

const editor = () => screen.getByRole('textbox', { name: 'Message' });

function caretAt(node: Node, offset: number) {
  const range = document.createRange();
  range.setStart(node, offset);
  range.collapse(true);
  const selection = window.getSelection()!;
  selection.removeAllRanges();
  selection.addRange(range);
}

/** The text node the caret is in, made if the field has none yet. */
function caretNode(): Text {
  const root = editor();
  const node = window.getSelection()?.anchorNode;
  if (node && node.nodeType === 3 && root.contains(node)) return node as Text;
  const last = root.lastChild;
  const text =
    last?.nodeType === 3 ? (last as Text) : root.appendChild(document.createTextNode(''));
  caretAt(text, text.data.length);
  return text;
}

/** What the browser does for a key or an input method: it changes the text before the caret. */
function browserEdit(remove: number, insert: string, composing = false) {
  const node = caretNode();
  const at = window.getSelection()!.anchorOffset;
  node.data = node.data.slice(0, at - remove) + insert + node.data.slice(at);
  caretAt(node, at - remove + insert.length);
  fireEvent.input(editor(), { isComposing: composing });
}

const type = (text: string) => {
  for (const char of text) browserEdit(0, char);
};

async function settle() {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(250);
  });
}

const key = (name: string, init: KeyboardEventInit = {}) =>
  fireEvent.keyDown(editor(), { key: name, ...init });

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) =>
      ({
        matches: false,
        media: query,
        addEventListener() {},
        removeEventListener() {},
      }) as unknown as MediaQueryList,
  );
  search.mockReset().mockImplementation(async () => GROUPS);
  submit.mockClear();
  last = EMPTY_MENTION_VALUE;
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

async function open(text = 'Use @') {
  render(<Field />);
  editor().focus();
  type(text);
  await settle();
}

const tag = () => editor().querySelector('[data-slot="mention-tag"]');

describe('MentionField', () => {
  it('lists the groups at "@", with the count for a screen reader and the item chosen', async () => {
    await open();
    expect(screen.getByRole('listbox', { name: 'Tag' })).toBeTruthy();
    expect(screen.getByText('Skills')).toBeTruthy();
    expect(screen.getByText('This agent has no access')).toBeTruthy();
    expect(screen.getByText('3 results.')).toBeTruthy();
    const chosen = screen.getByRole('option', { name: /code-review/ });
    // The field names the chosen item from a timer it starts once the list has opened.
    await settle();
    expect(editor().getAttribute('aria-activedescendant')).toBe(chosen.id);
  });

  it('picks with Enter into a tag, which does not send', async () => {
    await open();
    key('Enter');
    expect(last.text).toBe('Use @code-review ');
    expect(last.mentions).toEqual([
      { id: 'skill:cr', label: 'code-review', icon: 'file-code', start: 4 },
    ]);
    expect(submit).not.toHaveBeenCalled();
    expect(tag()?.getAttribute('contenteditable')).toBe('false');
    expect(tag()?.textContent).toBe('@code-review');
    expect(tag()?.querySelector('svg')).toBeTruthy();
    expect(screen.queryByRole('listbox')).toBeNull();
  });

  it('skips an unavailable item with the arrows', async () => {
    await open();
    key('ArrowDown');
    key('Enter');
    expect(last.text).toBe('Use @slack ');
  });

  it('closes on Escape, keeps the text, and then sends on Enter', async () => {
    await open('Use @co');
    key('Escape');
    expect(screen.queryByRole('listbox')).toBeNull();
    type('d');
    await settle();
    expect(screen.queryByRole('listbox')).toBeNull();
    key('Enter');
    expect(submit).toHaveBeenCalledOnce();
    expect(last.text).toBe('Use @cod');
  });

  it('keeps what was typed while the list loaded, and picks nothing stale', async () => {
    await open('@');
    search.mockImplementationOnce(() => new Promise(() => {}));
    type('co');
    key('Enter');
    expect(last.text).toBe('@co');
    expect(submit).not.toHaveBeenCalled();
  });

  it('cancels the search before', async () => {
    await open('@a');
    const first = search.mock.calls.at(-1)![1];
    type('b');
    await settle();
    expect(first.aborted).toBe(true);
    expect(search.mock.calls.at(-1)![0]).toBe('ab');
  });

  it('deletes a tag as one with Backspace, and undo brings it back', async () => {
    await open();
    key('Enter');
    key('Backspace'); // the space: the browser's own
    browserEdit(1, '');
    expect(key('Backspace')).toBe(false);
    expect(last).toEqual({ text: 'Use ', mentions: [] });
    key('z', { ctrlKey: true });
    expect(last.text).toBe('Use @code-review');
    expect(last.mentions).toHaveLength(1);
    key('z', { ctrlKey: true, shiftKey: true });
    expect(last.text).toBe('Use ');
  });

  it('deletes a tag for a touch keyboard, which says so in beforeinput', async () => {
    await open();
    key('Enter');
    browserEdit(1, '');
    const event = new InputEvent('beforeinput', {
      inputType: 'deleteContentBackward',
      cancelable: true,
    });
    act(() => {
      editor().dispatchEvent(event);
    });
    expect(event.defaultPrevented).toBe(true);
    expect(last.text).toBe('Use ');
  });

  it('steps over a tag with the arrow keys', async () => {
    await open();
    key('Enter');
    browserEdit(1, '');
    key('ArrowLeft');
    type('the ');
    expect(last.text).toBe('Use the @code-review');
    key('ArrowRight');
    type('!');
    expect(last.text).toBe('Use the @code-review!');
    expect(last.mentions[0]!.start).toBe(8);
  });

  it('copies the "@label" of a tag as text, and pastes as plain text', async () => {
    await open();
    key('Enter');
    const range = document.createRange();
    range.selectNodeContents(editor());
    window.getSelection()!.removeAllRanges();
    window.getSelection()!.addRange(range);
    const setData = vi.fn();
    fireEvent.copy(editor(), { clipboardData: { setData } });
    expect(setData).toHaveBeenCalledWith('text/plain', 'Use @code-review ');
    fireEvent.paste(editor(), { clipboardData: { getData: () => 'a\r\nb' } });
    expect(last).toEqual({ text: 'a\nb', mentions: [] });
  });

  it('turns a pasted address into a tag, and undo brings the address back', async () => {
    const resolve = vi.fn(async () => ({ id: 'object:218', label: 'web#218' }));
    render(<Field onPasteText={resolve} />);
    editor().focus();
    type('See ');
    const url = 'https://github.com/acme/web/pull/218';
    fireEvent.paste(editor(), { clipboardData: { getData: () => url } });
    await settle();
    expect(last.text).toBe('See @web#218');
    expect(last.mentions[0]).toMatchObject({ id: 'object:218', start: 4 });
    key('z', { ctrlKey: true });
    expect(last).toEqual({ text: `See ${url}`, mentions: [] });
  });

  it('starts a line with Shift+Enter, and with Enter where a touch keyboard sends by its button', async () => {
    const { rerender } = render(<Field />);
    editor().focus();
    type('a');
    key('Enter', { shiftKey: true });
    expect(last.text).toBe('a\n');
    rerender(<Field submitOnEnter={false} />);
    key('Enter');
    expect(last.text).toBe('a\n\n');
    expect(submit).not.toHaveBeenCalled();
  });

  it('draws a new value from the parent and marks a refused tag', () => {
    const value: MentionFieldValue = {
      text: 'Use @jira',
      mentions: [{ id: 'tool:jira', label: 'jira', start: 4 }],
    };
    const { rerender } = render(
      <MentionField aria-label="Message" value={value} onChange={() => {}} />,
    );
    const before = tag();
    rerender(
      <MentionField
        aria-label="Message"
        value={{ ...value, mentions: [{ ...value.mentions[0]!, invalid: 'No access' }] }}
        onChange={() => {}}
      />,
    );
    expect(tag()).toBe(before);
    expect(tag()?.getAttribute('title')).toBe('No access');
    rerender(<MentionField aria-label="Message" value={EMPTY_MENTION_VALUE} onChange={() => {}} />);
    expect(editor().textContent).toBe('');
  });

  it('opens the same list from a button, and takes its "@" back when nothing is picked', async () => {
    const handle = React.createRef<MentionFieldHandle>();
    render(<Field handle={handle} />);
    editor().focus();
    type('hi');
    act(() => handle.current!.openList());
    await settle();
    expect(last.text).toBe('hi @');
    expect(screen.getByRole('listbox')).toBeTruthy();
    key('Escape');
    expect(last.text).toBe('hi');
  });
});

/**
 * Vietnamese. An input method such as the one in macOS or a phone composes a word; Unikey on Windows
 * deletes and types again. Neither may lose a letter or break a tag.
 */
describe('MentionField and input methods', () => {
  /** Telex "Vieejt": each step replaces the letters composed so far. */
  function compose(steps: string[]) {
    fireEvent.compositionStart(editor());
    let held = '';
    for (const step of steps) {
      browserEdit(held.length, step, true);
      held = step;
      expect(fireEvent.keyDown(editor(), { key: 'Process', keyCode: 229, isComposing: true })).toBe(
        true,
      );
    }
    fireEvent.compositionEnd(editor());
  }

  it('keeps the nodes it composes in, so a word is not ended early', async () => {
    await open();
    key('Enter');
    const node = caretNode();
    compose(['V', 'Vi', 'Vie', 'Viê', 'Việ', 'Việt']);
    expect(caretNode()).toBe(node);
    expect(last.text).toBe('Use @code-review Việt');
    expect(last.mentions[0]!.start).toBe(4);
    expect(tag()?.textContent).toBe('@code-review');
  });

  it('composes right before a tag', async () => {
    await open('@');
    key('Enter');
    caretAt(editor().firstChild!, 1);
    compose(['d', 'đ']);
    type(' ');
    expect(last.text).toBe('đ @code-review ');
    expect(last.mentions[0]!.start).toBe(2);
  });

  it('neither picks nor sends with the Enter that ends a word', async () => {
    await open('@');
    fireEvent.compositionStart(editor());
    browserEdit(0, 'mã', true);
    fireEvent.keyDown(editor(), { key: 'Enter', keyCode: 229, isComposing: true });
    expect(last.text).toBe('@mã');
    expect(submit).not.toHaveBeenCalled();
    fireEvent.compositionEnd(editor());
    await settle();
    expect(search.mock.calls.at(-1)![0]).toBe('mã');
  });

  it('searches for the word as it is composed', async () => {
    await open('@');
    fireEvent.compositionStart(editor());
    browserEdit(0, 'lo', true);
    await settle();
    expect(search.mock.calls.at(-1)![0]).toBe('lo');
    browserEdit(2, 'lỗi', true);
    fireEvent.compositionEnd(editor());
    await settle();
    expect(search.mock.calls.at(-1)![0]).toBe('lỗi');
  });

  it('undoes a composed word as one step', async () => {
    render(<Field />);
    editor().focus();
    compose(['a', 'á']);
    key('z', { ctrlKey: true });
    expect(last.text).toBe('');
  });

  it('leaves the Backspace Unikey types with to the browser, also just after a tag', async () => {
    await open();
    key('Enter');
    // "as" becomes "á": a letter, then Backspace and the accented one.
    type('a');
    expect(key('Backspace')).toBe(true);
    browserEdit(1, '');
    browserEdit(0, 'á');
    expect(last.text).toBe('Use @code-review á');
    expect(last.mentions).toHaveLength(1);
  });

  it('does not count the <br> a browser leaves in an emptied field', async () => {
    render(<Field />);
    type('a');
    editor().replaceChildren(document.createElement('br'));
    fireEvent.input(editor());
    expect(last.text).toBe('');
  });
});
