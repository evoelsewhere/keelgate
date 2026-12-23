// Text of someone else's that a person reads before it runs. Characters that show nothing, or turn
// the direction of the text around, would let it read as something it is not.

/** Control characters but tab and newline, joiners, direction marks, blanks that take no space, tags. */
const UNSEEN =
  /[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180b-\u180f\u200b-\u200f\u2028-\u202e\u2060-\u206f\u3164\ufeff\uffa0\ufff0-\ufffb]|[\u{e0000}-\u{e0fff}]/gu;

/** `text` with each unseen character written out, such as `<U+202E>`. */
export const visible = (text: string): string =>
  text.replace(
    UNSEEN,
    (char) => `<U+${char.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0')}>`,
  );
