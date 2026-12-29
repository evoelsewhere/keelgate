'use client';

/**
 * @tier 3 — dashboard-scoped. The page the console opens on: the widgets a person chose, in their
 * order, for one period. Arranging them works on a draft that is saved with the person's preferences.
 */

import { useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import {
  Button,
  Card,
  EmptyState,
  Grid,
  Heading,
  Icon,
  SegmentedControl,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { PageHeader, useIsWide } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { PERIOD_OPTIONS, isPeriod } from '../../agents/_lib/spend';
import { usePermissions } from '../../_components/permissions-provider';
import { usePreferences } from '../../_preferences/preferences-context';
import {
  DASHBOARD_DEFAULTS,
  type DashboardPreferences,
  type DashboardPreset,
  type PlacedWidget,
} from '../../_preferences/preferences.schema';
import { ResourceProvider } from '../_hooks/use-resource';
import {
  NEWEST_SET,
  PRESETS,
  addWidget,
  availableWidgets,
  moveWidget,
  presetWidgets,
  removeWidget,
  resizeWidget,
  shownWidgets,
  untoldWidgets,
  type WidgetInfo,
} from '../_lib/widgets';
import { LiveSign } from './live-sign';
import { SetupSteps } from './setup-steps';
import { WidgetCard, moveButtonId, type MoveDirection } from './widget-card';

/** Read by screen readers only: where a widget went. */
const UNSEEN = {
  position: 'absolute',
  width: 1,
  height: 1,
  overflow: 'hidden',
  clipPath: 'inset(50%)',
  whiteSpace: 'nowrap',
} as const;

function WidgetsLoading() {
  return (
    <Grid
      cols={{ base: 1, lg: 2 }}
      gap="comfortable"
      role="status"
      aria-label="Loading the dashboard"
      aria-busy="true"
    >
      <Card style={{ gridColumn: '1 / -1', height: 104 }} />
      {Array.from({ length: 4 }, (_, i) => (
        <Card key={i} style={{ height: 280 }}>
          <Stack gap="comfortable" padding="comfortable">
            <Skeleton shape="line" width="quarter" size="sm" />
            <Skeleton shape="block" width="full" size="xl" />
          </Stack>
        </Card>
      ))}
    </Grid>
  );
}

/** The widgets that are not on the dashboard, each with what it answers. */
function AddWidgets({
  offered,
  onAdd,
}: {
  offered: WidgetInfo[];
  onAdd: (widget: WidgetInfo) => void;
}) {
  return (
    <Card role="region" aria-label="Add widgets">
      <Stack gap="cozy" padding="comfortable">
        <Heading variant="label" level={2}>
          Add widgets
        </Heading>
        {offered.length === 0 ? (
          <Text size="supporting" color="muted">
            Every widget is on your dashboard.
          </Text>
        ) : (
          <Grid cols={{ base: 1, md: 2, xl: 3 }} gapX="relaxed" gapY="cozy">
            {offered.map((w) => (
              <Stack key={w.id} direction="horizontal" align="center" gap="cozy" minWidth="none">
                <Stack gap="none" grow minWidth="none">
                  <Text size="supporting" weight="emphasis">
                    {w.title}
                  </Text>
                  <Text size="caption" color="muted">
                    {w.description}
                  </Text>
                </Stack>
                <Button
                  size="xs"
                  variant="outline"
                  aria-label={`Add ${w.title}`}
                  onClick={() => onAdd(w)}
                >
                  <Icon name="plus" size="2xs" />
                  Add
                </Button>
              </Stack>
            ))}
          </Grid>
        )}
      </Stack>
    </Card>
  );
}

/** Told once to a person who arranged their own dashboard, where nothing changes by itself. */
function NewWidgets({
  widgets,
  onShow,
  onDismiss,
}: {
  widgets: WidgetInfo[];
  onShow: () => void;
  onDismiss: () => void;
}) {
  const names = widgets.slice(0, 2).map((w) => w.title);
  return (
    <Stack direction="horizontal" align="center" gap="snug" wrap role="note">
      <Text size="caption" color="muted">
        {widgets.length === 1
          ? `There is a new widget: ${names[0]}.`
          : `There are ${widgets.length} new widgets, such as ${names.join(' and ')}.`}
      </Text>
      <Button size="xs" variant="outline" onClick={onShow}>
        Look at them
      </Button>
      <Button size="xs" variant="ghost" onClick={onDismiss}>
        Dismiss
      </Button>
    </Stack>
  );
}

export function DashboardPage() {
  const { preferences, unread, updatePreferences } = usePreferences();
  const { scopes, loaded } = usePermissions();
  const { period, preset, widgets: saved, toldOf } = preferences.dashboard;
  /** The arrangement being made; null while none is. Its own null list is the preset as it comes. */
  const [draft, setDraft] = useState<Pick<DashboardPreferences, 'preset' | 'widgets'> | null>(null);
  const [dragged, setDragged] = useState<string | null>(null);
  const [over, setOver] = useState<string | null>(null);
  const [moved, setMoved] = useState<{ id: string; direction: MoveDirection } | null>(null);
  const [said, setSaid] = useState('');
  const customize = useRef<HTMLButtonElement>(null);

  const wide = useIsWide();
  const arranging = draft !== null;
  const current = draft ?? { preset, widgets: saved };
  const placed = current.widgets ?? presetWidgets(current.preset);
  const shown = shownWidgets(placed, scopes);

  const saveDashboard = (change: Partial<DashboardPreferences>) =>
    updatePreferences((prev) => ({ ...prev, dashboard: { ...prev.dashboard, ...change } }));
  const arrange = (widgets: PlacedWidget[]) => setDraft({ preset: current.preset, widgets });
  const startArranging = () => {
    setDraft({ preset, widgets: saved });
    // The list to add widgets from shows the new ones.
    if (toldOf < NEWEST_SET && saved !== null) saveDashboard({ toldOf: NEWEST_SET });
  };
  // Who keeps a preset sees new widgets in it, and is told nothing.
  const news = saved === null || arranging ? [] : untoldWidgets(saved, toldOf, scopes);

  const stop = () => {
    setDraft(null);
    setDragged(null);
    setOver(null);
    setSaid('');
    // The buttons that ended it are gone, so the focus goes back to where it began.
    requestAnimationFrame(() => customize.current?.focus());
  };

  const move = (id: string, title: string, targetIndex: number, direction: MoveDirection) => {
    const target = shown[targetIndex];
    if (!target) return;
    arrange(moveWidget(placed, id, target.info.id));
    setMoved({ id, direction });
    setSaid(`${title} is now ${targetIndex + 1} of ${shown.length}`);
  };

  // Moving a widget in the page takes the focus from its button. At an end that button is disabled.
  useEffect(() => {
    if (!moved) return;
    const button = (d: MoveDirection) =>
      document.getElementById(moveButtonId(moved.id, d)) as HTMLButtonElement | null;
    const same = button(moved.direction);
    (same && !same.disabled
      ? same
      : button(moved.direction === 'earlier' ? 'later' : 'earlier')
    )?.focus();
  }, [moved]);

  const drop = (targetId: string) => {
    if (dragged && dragged !== targetId) arrange(moveWidget(placed, dragged, targetId));
    setDragged(null);
    setOver(null);
  };

  const periodControl = (
    <SegmentedControl
      aria-label="Period"
      value={period}
      onChange={(value) => isPeriod(value) && saveDashboard({ period: value })}
      options={PERIOD_OPTIONS}
    />
  );

  return (
    <ResourceProvider>
      <Stack gap="comfortable" minWidth="none">
        <PageHeader
          title="Dashboard"
          description={
            arranging
              ? 'Drag a widget, or use its buttons. Nothing changes until you save.'
              : 'What needs you, what your agents are doing and what it costs.'
          }
          {...(!arranging && loaded && shown.length > 0 && { status: <LiveSign /> })}
          actions={
            arranging ? (
              <>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => setDraft({ preset: DASHBOARD_DEFAULTS.preset, widgets: null })}
                >
                  Reset to default
                </Button>
                <Button size="sm" variant="outline" onClick={stop}>
                  Cancel
                </Button>
              </>
            ) : (
              <>
                {wide && periodControl}
                <Button
                  ref={customize}
                  size="sm"
                  variant="outline"
                  // An arrangement made from the defaults would replace the saved one.
                  disabled={!loaded || unread}
                  title={unread ? 'Your saved dashboard has not loaded yet' : undefined}
                  onClick={startArranging}
                >
                  <Icon name="sliders-horizontal" size="xs" />
                  Customize
                </Button>
              </>
            )
          }
          primaryAction={
            arranging ? (
              <Button
                size="sm"
                onClick={() => {
                  saveDashboard({
                    ...draft,
                    ...(draft.widgets !== null && { toldOf: NEWEST_SET }),
                  });
                  stop();
                }}
              >
                Save
              </Button>
            ) : (
              <Button size="sm" asChild>
                <Link href={APP_ROUTES.chat}>
                  <Icon name="play" size="xs" />
                  Start work
                </Link>
              </Button>
            )
          }
        />
        {/* On a phone the header's row holds its two buttons, so the period has its own. */}
        {!wide && !arranging && <Stack align="start">{periodControl}</Stack>}
        <Text as="span" aria-live="polite" style={UNSEEN}>
          {said}
        </Text>
        {news.length > 0 && (
          <NewWidgets
            widgets={news}
            onShow={startArranging}
            onDismiss={() => saveDashboard({ toldOf: NEWEST_SET })}
          />
        )}
        {arranging && (
          <Stack direction="horizontal" align="center" gap="snug" wrap>
            <Text size="caption" color="muted">
              Start from
            </Text>
            <SegmentedControl
              aria-label="Start from"
              // Once it is changed, the arrangement is the person's own and neither of the two.
              value={current.widgets === null ? current.preset : ''}
              onChange={(value) => {
                setDraft({ preset: value as DashboardPreset, widgets: null });
                const label = PRESETS.find((p) => p.value === value)!.label;
                setSaid(`${label}, ${presetWidgets(value as DashboardPreset).length} widgets`);
              }}
              options={[...PRESETS]}
            />
          </Stack>
        )}
        {arranging ? (
          <AddWidgets
            offered={availableWidgets(placed, scopes)}
            onAdd={(w) => {
              arrange(addWidget(placed, w.id));
              setSaid(`${w.title} added at the end`);
            }}
          />
        ) : (
          <SetupSteps />
        )}
        {!loaded ? (
          <WidgetsLoading />
        ) : shown.length === 0 ? (
          <EmptyState
            icon="layout-dashboard"
            title="Your dashboard is empty"
            description="Add the widgets you want to see first."
            {...(!arranging && {
              action: (
                <Button size="sm" variant="outline" onClick={startArranging}>
                  Customize
                </Button>
              ),
            })}
          />
        ) : (
          <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
            {shown.map((widget, i) => {
              const { id, title } = widget.info;
              return (
                <WidgetCard
                  key={id}
                  widget={widget}
                  period={period}
                  {...(arranging && {
                    arranging: {
                      first: i === 0,
                      last: i === shown.length - 1,
                      dragging: dragged === id,
                      dropTarget: over === id && dragged !== null && dragged !== id,
                      onMove: (direction) =>
                        move(id, title, direction === 'earlier' ? i - 1 : i + 1, direction),
                      onResize: () => arrange(resizeWidget(placed, id)),
                      onRemove: () => {
                        arrange(removeWidget(placed, id));
                        setSaid(`${title} removed`);
                      },
                      onDragStart: () => setDragged(id),
                      onDragOver: () => setOver(id),
                      onDragEnd: () => {
                        setDragged(null);
                        setOver(null);
                      },
                      onDrop: () => drop(id),
                    },
                  })}
                />
              );
            })}
          </Grid>
        )}
      </Stack>
    </ResourceProvider>
  );
}
