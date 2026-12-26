'use client';

/**
 * @tier 3: factories-scoped. The Flow tab: the diagram with its legend and tools, the chosen step beside it (in a sheet
 * where there is no room), and the tickets under it. A phone gets the steps as a list.
 */

import { useEffect, useMemo, useState, type KeyboardEvent, type ReactNode } from 'react';
import {
  BottomSheet,
  Button,
  Card,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  SectionHeading,
  SidePanel,
  SidePanelBody,
  SidePanelHeader,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { useIsWide } from '@keelgate/components';
import type { FactoryActivity, FactoryTicket } from '@keelgate/shared/api';
import type { FlowInput } from '../../_lib/flow-layout';
import { layoutInput, wayOf, type FlowModel, type NodeKind } from '../../_lib/flow-model';
import { ticketName } from '../../_lib/factory-words';
import { FlowDiagram, fitFlow, useWidth, ZOOM, type Zoom } from './flow-diagram';
import { FlowList, FlowText } from './flow-list';
import { KindChip } from './flow-node';
import { StepPanel } from './step-panel';
import { TicketList } from './ticket-list';
import { KIND_LOOK } from './tones';

/** From this width of the page the chosen step stands on the diagram, at its right. */
const BESIDE = 1120;
const PANEL_WIDTH = 288;
const PANEL_INSET = 12;
/** Tickets under the diagram. The rest are on their own tab. */
const FIRST_TICKETS = 6;

const KINDS = Object.keys(KIND_LOOK) as NodeKind[];

function Legend({ model, working }: { model: FlowModel; working: boolean }) {
  const used = KINDS.filter((k) => model.nodes.some((n) => n.kind === k));
  return (
    <Stack direction="horizontal" align="center" gap="cozy" wrap aria-hidden>
      {used.map((kind) => (
        <Stack key={kind} direction="horizontal" align="center" gap="tight">
          <KindChip kind={kind} size={18} />
          <Text as="span" size="caption" color="muted">
            {KIND_LOOK[kind].label}
          </Text>
        </Stack>
      ))}
      {working && (
        <Stack direction="horizontal" align="center" gap="tight">
          <Stack
            style={{ width: 7, height: 7, borderRadius: 4, background: 'var(--color-accent)' }}
          />
          <Text as="span" size="caption" color="muted">
            In work
          </Text>
        </Stack>
      )}
    </Stack>
  );
}

function FollowMenu({
  tickets,
  followed,
  onFollow,
}: {
  tickets: FactoryTicket[];
  followed: FactoryTicket | null;
  onFollow: (id: string | null) => void;
}) {
  if (followed) {
    return (
      <Button variant="accent-outline" size="sm" onClick={() => onFollow(null)}>
        <Icon name="route" size="2xs" />
        {ticketName(followed)}
        <Icon name="close" size="2xs" label="Stop following" />
      </Button>
    );
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm" disabled={tickets.length === 0}>
          <Icon name="route" size="2xs" />
          Follow a ticket
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" style={{ maxHeight: 320, overflowY: 'auto' }}>
        {tickets.map((t) => (
          <DropdownMenuItem key={t.id} onSelect={() => onFollow(t.id)}>
            <Text as="span" size="supporting" style={{ whiteSpace: 'nowrap' }}>
              {ticketName(t)}
            </Text>
            <Stack style={{ maxWidth: 260 }}>
              <Text as="span" size="caption" color="muted" truncate>
                {t.objects.length > 0 ? t.title : t.run.agent.name}
              </Text>
            </Stack>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function ZoomTools({ scale, onZoom }: { scale: number; onZoom: (zoom: Zoom) => void }) {
  const by = (step: number) =>
    onZoom(Math.round(Math.min(ZOOM.max, Math.max(ZOOM.min, scale + step)) * 10) / 10);
  return (
    <Stack direction="horizontal" align="center" gap="none" role="group" aria-label="Zoom">
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label="Zoom out"
        disabled={scale <= ZOOM.min}
        onClick={() => by(-ZOOM.step)}
      >
        <Icon name="minus" size="2xs" />
      </Button>
      <Stack align="center" style={{ width: 42 }} role="status">
        <Text as="span" size="caption" color="muted" tabular>
          {Math.round(scale * 100)}%
        </Text>
      </Stack>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label="Zoom in"
        disabled={scale >= ZOOM.max}
        onClick={() => by(ZOOM.step)}
      >
        <Icon name="plus" size="2xs" />
      </Button>
      <Button variant="ghost" size="sm" onClick={() => onZoom('fit')}>
        Fit
      </Button>
    </Stack>
  );
}

/** The way of the followed ticket in words, which is also what a screen reader gets of the drawn one. */
function Way({ ticket, model }: { ticket: FactoryTicket; model: FlowModel }) {
  const title = (id: string) => model.nodes.find((n) => n.id === id)?.title ?? id;
  const way = wayOf(ticket).map(title);
  const lost = ticket.path.some((p) => !p.step);
  return (
    <Stack role="status" paddingInline="comfortable" paddingBlock="snug">
      <Text size="caption" color="muted">
        <Text as="span" size="caption" weight="strong">
          {ticketName(ticket)}
        </Text>{' '}
        {way.length > 0 ? `went through ${way.join(', ')}.` : 'was at no step that is known.'}
        {lost && ' For some of its runs the step is not known.'}
        {ticket.others_hidden && ' Runs that you may not see are left out.'}
      </Text>
    </Stack>
  );
}

function Hairline({ children }: { children: ReactNode }) {
  return (
    <Stack style={{ boxShadow: 'inset 0 -1px 0 var(--color-border-subtle)' }}>{children}</Stack>
  );
}

export interface FlowTabProps {
  model: FlowModel;
  activity: FactoryActivity | null;
  /** Why the activity could not be read. */
  activityError: string | null;
  selected: string | null;
  onSelect: (id: string | null) => void;
  followed: string | null;
  onFollow: (id: string | null) => void;
  onAllTickets: () => void;
}

export function FlowTab({
  model,
  activity,
  activityError,
  selected: selectedInAddress,
  onSelect: selectInAddress,
  followed: followedId,
  onFollow,
  onAllTickets,
}: FlowTabProps) {
  const wide = useIsWide();
  // A sheet has its own entry in the browser's history, which its close goes back over. So on a phone the chosen step is
  // not in the address too.
  const [inSheet, setInSheet] = useState(selectedInAddress);
  const selected = wide ? selectedInAddress : inSheet;
  const onSelect = wide ? selectInAddress : setInSheet;
  const [root, room] = useWidth();
  const beside = wide && room >= BESIDE;
  const [frame, width] = useWidth();
  const [zoom, setZoom] = useState<Zoom>('fit');
  const tickets = useMemo(() => activity?.tickets ?? [], [activity]);
  const node = model.nodes.find((n) => n.id === selected) ?? null;
  const followed = tickets.find((t) => t.id === followedId) ?? null;

  const atWork = useMemo(() => {
    const map = new Map<string, FactoryTicket[]>();
    for (const t of tickets) {
      if (t.group !== 'resting' && t.step) map.set(t.step, [...(map.get(t.step) ?? []), t]);
    }
    return map;
  }, [tickets]);

  // The page reads the factory again and again. Only what changes the drawing draws it again.
  const shape = JSON.stringify(layoutInput(model));
  const drawn = useMemo(
    () => (wide && width > 0 ? fitFlow(JSON.parse(shape) as FlowInput, width, zoom) : null),
    [shape, wide, width, zoom],
  );

  // What was chosen in the panel or in the address may be out of sight.
  const sized = drawn !== null;
  useEffect(() => {
    if (!selected || !sized) return;
    root.current?.querySelector(`[data-node="${CSS.escape(selected)}"]`)?.scrollIntoView?.({
      block: 'nearest',
      inline: 'nearest',
      behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth',
    });
  }, [root, selected, sized, width]);

  const close = () => {
    const last = selected;
    onSelect(null);
    if (last) {
      root.current?.querySelector<HTMLElement>(`[data-node="${CSS.escape(last)}"]`)?.focus();
    }
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key !== 'Escape' || !beside || !node || event.defaultPrevented) return;
    event.preventDefault();
    close();
  };

  const panel = node && (
    <StepPanel
      model={model}
      node={node}
      activity={activity}
      tickets={atWork.get(node.id) ?? []}
      onSelect={(id) => (id === null ? close() : onSelect(id))}
      heading={beside ? 'closable' : wide ? 'none' : 'plain'}
    />
  );
  const legend = <Legend model={model} working={atWork.size > 0} />;
  const follow = <FollowMenu tickets={tickets} followed={followed} onFollow={onFollow} />;

  return (
    <Stack ref={root} gap="comfortable" onKeyDown={onKeyDown}>
      <Stack direction="horizontal" gap="comfortable" align="start" minWidth="none">
        <Stack grow minWidth="none" gap="comfortable">
          <Card>
            <Hairline>
              <Stack
                direction={{ base: 'vertical', lg: 'horizontal' }}
                align="stretch"
                justify="between"
                gap="snug"
                paddingInline="comfortable"
                paddingBlock="snug"
              >
                <Stack justify="center">{legend}</Stack>
                <Stack direction="horizontal" align="center" gap="snug" shrink>
                  {follow}
                  {drawn && <ZoomTools scale={drawn.scale} onZoom={setZoom} />}
                </Stack>
              </Stack>
            </Hairline>
            {followed && (
              <Hairline>
                <Way ticket={followed} model={model} />
              </Hairline>
            )}
            <Stack ref={frame} minWidth="none" style={{ position: 'relative' }}>
              {!wide ? (
                <FlowList model={model} atWork={atWork} onSelect={onSelect} />
              ) : drawn ? (
                <>
                  <FlowText model={model} atWork={atWork} />
                  <FlowDiagram
                    model={model}
                    drawn={drawn}
                    frame={width}
                    covered={beside && node ? PANEL_WIDTH + PANEL_INSET : 0}
                    atWork={atWork}
                    selected={selected}
                    onSelect={onSelect}
                    followed={followed}
                  />
                  {beside && panel && (
                    <Stack
                      role="region"
                      aria-label={`Step ${node.title}`}
                      padding="comfortable"
                      style={{
                        position: 'absolute',
                        top: PANEL_INSET,
                        right: PANEL_INSET,
                        width: PANEL_WIDTH,
                        maxHeight: `calc(100% - ${2 * PANEL_INSET}px)`,
                        overflowY: 'auto',
                        borderRadius: 12,
                        border: '1px solid var(--color-border)',
                        background: 'var(--color-surface)',
                        boxShadow: 'var(--shadow-elevated)',
                      }}
                    >
                      {panel}
                    </Stack>
                  )}
                </>
              ) : (
                <Stack padding="comfortable">
                  <Skeleton shape="block" width="full" size="lg" />
                </Stack>
              )}
            </Stack>
            {model.observed && (
              <Stack
                paddingInline="comfortable"
                paddingBlock="snug"
                style={{ boxShadow: 'inset 0 1px 0 var(--color-border-subtle)' }}
              >
                <Text size="caption" color="subtle">
                  Drawn from the triggers and from the runs that one agent handed to another in the
                  last 7 days. A flow in keelgate.yml gives the steps names and an order.
                </Text>
              </Stack>
            )}
          </Card>

          <Stack gap="snug">
            <Stack direction="horizontal" align="center" justify="between" gap="snug">
              <SectionHeading title="Tickets" />
              {tickets.length > FIRST_TICKETS && (
                <Button variant="ghost" size="sm" onClick={onAllTickets}>
                  All tickets
                </Button>
              )}
            </Stack>
            {tickets.length > 0 ? (
              <TicketList
                model={model}
                tickets={tickets.slice(0, FIRST_TICKETS)}
                onFollow={(id) => {
                  onFollow(id);
                  root.current?.scrollIntoView?.({ block: 'start' });
                }}
              />
            ) : (
              <TicketsMissing activity={activity} error={activityError} />
            )}
          </Stack>
        </Stack>
      </Stack>

      {/* Until the page is measured nobody knows which of the two it is. */}
      {!beside && wide && room > 0 && (
        <SidePanel open={node !== null} onClose={() => onSelect(null)} width={360}>
          <SidePanelHeader title={node?.title ?? 'Step'} />
          <SidePanelBody>{panel}</SidePanelBody>
        </SidePanel>
      )}
      {!wide && (
        <BottomSheet
          open={node !== null}
          onOpenChange={(open) => !open && onSelect(null)}
          title={node?.title ?? 'Step'}
        >
          <Stack padding="comfortable">{panel}</Stack>
        </BottomSheet>
      )}
    </Stack>
  );
}

/** In place of the tickets while there are none to show. */
export function TicketsMissing({
  activity,
  error,
}: {
  activity: FactoryActivity | null;
  error: string | null;
}) {
  if (!activity && !error) {
    return (
      <Card>
        <Stack padding="comfortable" gap="cozy" role="status" aria-label="Loading tickets">
          <Skeleton shape="line" width="half" size="sm" />
          <Skeleton shape="line" width="third" size="sm" />
        </Stack>
      </Card>
    );
  }
  return (
    <Card>
      <Stack padding="comfortable" {...(error && { role: 'alert' })}>
        <Text size="supporting" color="muted">
          {error
            ? `What the agents did could not be read. ${error}`
            : 'No ticket in the runs of the last 30 days that you may see. An issue or a pull request shows here once an agent of this factory works on it.'}
        </Text>
      </Stack>
    </Card>
  );
}
