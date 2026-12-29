'use client';

/**
 * @tier 3 — chat-scoped. The body of the composer the chat page and the run page share: the message
 * field with its tags, the "+" button, what each page puts beside them, and what went wrong.
 */

import { useRef, type ComponentProps, type ReactNode } from 'react';
import {
  Button,
  Icon,
  MentionField,
  Stack,
  Text,
  type MentionFieldHandle,
  type MentionFieldProps,
} from '@keelgate/hades';
import type { useTagSearch } from '../_lib/use-tag-search';

export type ComposerProps = Pick<
  MentionFieldProps,
  | 'value'
  | 'onChange'
  | 'onSubmit'
  | 'submitOnEnter'
  | 'aria-label'
  | 'placeholder'
  | 'disabled'
  | 'autoFocus'
  | 'minRows'
  | 'maxRows'
  | 'onFocus'
  | 'onBlur'
> & {
  /** Null while the agent is not known: the field is then plain text. */
  search: ReturnType<typeof useTagSearch>;
  /** Beside the "+" button. */
  tools?: ReactNode;
  /** At the end of the footer: a hint and Send. */
  end: ReactNode;
  error?: string | null | undefined;
  /** One row, as a phone's run page has: "+", the field and `end`. */
  compact?: boolean;
  phone: boolean;
};

function AddButton({
  phone,
  disabled,
  onClick,
}: Pick<ComponentProps<typeof Button>, 'disabled' | 'onClick'> & { phone: boolean }) {
  return (
    <Button
      variant="ghost"
      size={phone ? 'icon' : 'icon-sm'}
      shape="pill"
      aria-label="Add to the message"
      title="Tag a skill, tool, repository, run or agent"
      disabled={disabled}
      onClick={onClick}
    >
      <Icon name="plus" size="2xs" label="" />
    </Button>
  );
}

export function Composer({
  search,
  tools,
  end,
  error,
  compact = false,
  phone,
  ...field
}: ComposerProps) {
  const ref = useRef<MentionFieldHandle>(null);
  const add = (
    <AddButton
      phone={phone}
      disabled={!search || field.disabled}
      onClick={() => ref.current?.openList()}
    />
  );
  const message = (
    <MentionField
      ref={ref}
      {...field}
      onSearch={search?.onSearch}
      onPasteText={search?.onPasteText}
    />
  );
  const alert = error && (
    <Text size="caption" color="status-error" role="alert">
      {error}
    </Text>
  );
  if (compact) {
    return (
      <Stack gap="tight" style={{ padding: '10px 10px 10px 8px' }}>
        {alert}
        <Stack direction="horizontal" align="end" gap="tight">
          {add}
          {/* The field's line stands level with the middle of the buttons. */}
          <Stack grow minWidth="none" style={{ paddingBlock: 7 }}>
            {message}
          </Stack>
          {end}
        </Stack>
      </Stack>
    );
  }
  // A tool too long for the line, such as a model's name, takes the next one.
  const pickers = (
    <Stack direction="horizontal" align="center" gap="tight" wrap grow={!phone} minWidth="none">
      {tools}
    </Stack>
  );
  return (
    <Stack gap="snug" style={{ padding: '14px 10px 10px 14px' }}>
      {message}
      {alert}
      {/* A phone has no room for the pickers between "+" and Send: they take a line above. */}
      <Stack gap="tight" style={{ marginLeft: -6 }}>
        {phone && tools && pickers}
        <Stack direction="horizontal" align="center" justify="between" gap="tight">
          {add}
          {!phone && pickers}
          {end}
        </Stack>
      </Stack>
    </Stack>
  );
}
