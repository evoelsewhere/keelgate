'use client';

/**
 * @tier 3 — events-scoped. One event in a dialog. Its buttons, and the left and right arrow keys,
 * step to the next newer or older loaded event without closing.
 */

import { useEffect } from 'react';
import { Button, Icon, Modal, ModalBody, ModalHeader, Stack } from '@keelgate/hades';
import { eventSummary } from '../_types';
import type { KeelgateEvent, SeenPrincipal } from '../_types';
import { effectsOf, findEvent } from './event-parts';
import { EventDetail } from './event-detail';

export interface EventDetailModalProps {
  event: KeelgateEvent;
  /** The loaded feed, newest first: the stepping order and where causes and effects are found. */
  events: KeelgateEvent[];
  principals: SeenPrincipal[];
  traceUrlTemplate: string;
  onOpen: (id: string) => void;
  onClose: () => void;
}

export function EventDetailModal({
  event,
  events,
  principals,
  traceUrlTemplate,
  onOpen,
  onClose,
}: EventDetailModalProps) {
  const index = events.indexOf(event);
  const newer = index > 0 ? events[index - 1] : undefined;
  const older = events[index + 1];

  useEffect(() => {
    const step = (key: KeyboardEvent) => {
      if (key.altKey || key.ctrlKey || key.metaKey || key.shiftKey) return;
      // The arrows move the cursor in a field.
      if ((key.target as HTMLElement).closest('input, textarea, select')) return;
      const next = key.key === 'ArrowLeft' ? newer : key.key === 'ArrowRight' ? older : undefined;
      if (next === undefined) return;
      key.preventDefault();
      onOpen(next.id);
    };
    window.addEventListener('keydown', step);
    return () => window.removeEventListener('keydown', step);
  }, [newer, older, onOpen]);

  return (
    <Modal open onClose={onClose} size="wide">
      <ModalHeader
        title={eventSummary(event)}
        actions={
          <Stack direction="horizontal" gap="tight">
            <Button
              size="icon-sm"
              variant="ghost"
              aria-label="Newer event"
              title="Newer event (left arrow)"
              disabled={newer === undefined}
              onClick={() => newer !== undefined && onOpen(newer.id)}
            >
              <Icon name="chevron-left" size="xs" label="" />
            </Button>
            <Button
              size="icon-sm"
              variant="ghost"
              aria-label="Older event"
              title="Older event (right arrow)"
              disabled={older === undefined}
              onClick={() => older !== undefined && onOpen(older.id)}
            >
              <Icon name="chevron-right" size="xs" label="" />
            </Button>
          </Stack>
        }
      />
      <ModalBody>
        <EventDetail
          event={event}
          principals={principals}
          traceUrlTemplate={traceUrlTemplate}
          cause={findEvent(events, event.keelgatecausedby)}
          effects={effectsOf(event, events)}
          onOpenEvent={onOpen}
        />
      </ModalBody>
    </Modal>
  );
}
