'use client';

/**
 * @tier 3 · run-page-scoped. A button of the run rail that opens more about one of its parts: in a
 * dialog, and on a phone in place, since the rail is in a sheet there that a dialog opens behind.
 */

import { useState, type ReactNode } from 'react';
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
} from '@keelgate/hades';
import { useRunLayout } from '../_lib/run-layout';

export function RailMore({
  label,
  title,
  description,
  notes,
  onOpen,
  wide = false,
  children,
}: {
  /** The words on the button. */
  label: string;
  title: string;
  description: string;
  /** Lines under the button. */
  notes?: ReactNode;
  onOpen?: () => void;
  /** The dialog is 880px, for content that stands in two columns. */
  wide?: boolean;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const phone = useRunLayout() === 'phone';
  const change = (next: boolean) => {
    if (next) onOpen?.();
    setOpen(next);
  };
  if (phone)
    return (
      <Collapsible open={open} onOpenChange={change}>
        <Stack direction="horizontal">
          <CollapsibleTrigger asChild>
            <Button variant="outline" size="xs">
              {label}
              <Icon name={open ? 'chevron-up' : 'chevron-down'} size="2xs" />
            </Button>
          </CollapsibleTrigger>
        </Stack>
        {notes}
        <CollapsibleContent>
          <Stack paddingTop="comfortable" minWidth="none">
            {children}
          </Stack>
        </CollapsibleContent>
      </Collapsible>
    );
  return (
    <>
      <Stack direction="horizontal">
        <Button variant="outline" size="xs" onClick={() => change(true)}>
          {label}
        </Button>
      </Stack>
      {notes}
      <Modal open={open} onClose={() => change(false)} size={wide ? 'wide' : 'xl'}>
        <ModalHeader title={title} description={description} />
        <ModalBody>{children}</ModalBody>
        <ModalFooter>
          <Button variant="outline" size="sm" onClick={() => change(false)}>
            Close
          </Button>
        </ModalFooter>
      </Modal>
    </>
  );
}
