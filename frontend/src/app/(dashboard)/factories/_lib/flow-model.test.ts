import { describe, expect, it } from 'vitest';
import type { Factory, FactoryActivity } from '@keelgate/shared/api';
import { toTriggerRow } from '../../triggers/_types';
import {
  DESK,
  DESK_AGENTS,
  DESK_TICKETS,
  DESK_TRIGGERS,
  DESK_WITHOUT_FLOW,
  NO_ACTIVITY,
  PLAIN_ACTIVITY,
  RELEASE_NOTES,
  triggerOf,
} from '../_components/factories-mock-data';
import { layoutFlow } from './flow-layout';
import {
  arrivals,
  edgesOfWay,
  flowModel,
  followers,
  isStart,
  layoutInput,
  wayOf,
  type FlowModel,
} from './flow-model';

const TRIGGERS = DESK_TRIGGERS.map(toTriggerRow);
const PARTS = { agents: DESK_AGENTS, triggers: TRIGGERS };
const at = (model: FlowModel, id: string) => model.nodes.find((n) => n.id === id)!;
const edges = (model: FlowModel, kind?: string) =>
  model.edges.filter((e) => !kind || e.kind === kind).map((e) => e.id);

describe('a flow of keelgate.yml', () => {
  const model = flowModel(DESK, PARTS, null);

  it('names the agents and what starts a step, also from outside', () => {
    const check = at(model, 'build-check');
    expect(check.lines).toEqual(['Build verifier', 'Risk reviewer']);
    expect(check.triggers.map((t) => t.name)).toEqual([
      'desk-build-check',
      'desk-build-check-risk',
      'desk-review-asked',
    ]);
    expect(at(model, 'talk').lines).toEqual(['a model chooses']);
    expect(at(model, 'person').lines).toEqual(['by hand']);
    expect(followers(model, 'build-check')).toEqual([
      { id: 'qa', title: 'QA', back: false, note: undefined },
      { id: 'build', title: 'Build', back: true, note: 'fails, twice at most' },
    ]);
  });

  it('says that something is off only when all of its triggers are', () => {
    expect(at(model, 'start:1')).toMatchObject({ title: 'New issue', off: true, lines: ['off'] });
    // Another trigger still starts it.
    expect(at(model, 'spec').off).toBe(false);
    const off = TRIGGERS.map((t) => ({ ...t, enabled: false }));
    const quiet = flowModel(DESK, { ...PARTS, triggers: off }, null);
    expect(at(quiet, 'build').lines).toEqual(['Builder', 'off']);
    // A trigger that the viewer may not see may be on.
    const blind = flowModel(DESK, { ...PARTS, triggers: null }, null);
    expect(blind.nodes.some((n) => n.off)).toBe(false);
    // The step before starts it too, however it does that.
    const after: Factory = {
      ...DESK,
      flow: {
        starts: [{ title: 'By hand', triggers: ['desk-new'], next: [{ step: 'b' }] }],
        steps: [
          { id: 'a', title: 'A', kind: 'work', agents: ['qa'], next: [{ step: 'b' }] },
          { id: 'b', title: 'B', kind: 'work', agents: ['scoper'] },
        ],
      },
    };
    expect(at(flowModel(after, PARTS, null), 'b').off).toBe(false);
  });

  it('shows the triggers of a step that nothing leads to as its start', () => {
    const triggers = [triggerOf('tag-pushed', 'writer', { event_type: 'release' })];
    const notes = flowModel(
      RELEASE_NOTES,
      { agents: null, triggers: triggers.map(toTriggerRow) },
      null,
    );
    expect(notes.nodes.map((n) => n.title)).toEqual(['tag-pushed', 'Write']);
    expect(edges(notes)).toEqual(['start:write>write']);
  });
});

describe('a factory without a flow', () => {
  it('joins the agents by the handovers, the more frequent way forward', () => {
    const model = flowModel(DESK_WITHOUT_FLOW, PARTS, PLAIN_ACTIVITY());
    expect(model.observed).toBe(true);
    expect(edges(model, 'next')).toContain('builder>build-verifier');
    expect(edges(model, 'back')).toEqual(
      expect.arrayContaining(['build-verifier<builder', 'spec-verifier<scoper']),
    );
    const steps = model.nodes.filter((n) => !isStart(n)).map((n) => n.id);
    expect(steps.slice(0, 4)).toEqual(['scoper', 'spec-verifier', 'product-owner', 'builder']);
    // It never handed anything over.
    expect(steps.at(-1)).toBe('watcher');
  });

  it('draws what comes from outside, and not the triggers between two agents', () => {
    const model = flowModel(DESK_WITHOUT_FLOW, PARTS, PLAIN_ACTIVITY());
    const starts = model.nodes.filter(isStart);
    expect(starts.map((n) => [n.title, ...n.lines])).toEqual([
      ['2 triggers', 'issues'],
      ['desk-spec', 'issues'],
      ['desk-comment', 'one of 7 agents'],
      ['desk-heartbeat', 'on a schedule'],
    ]);
    // The step still says what starts it.
    expect(at(model, 'qa').triggers.map((t) => t.name)).toContain('desk-qa');
  });

  it('draws every trigger where nothing ran, and lays both out', () => {
    const model = flowModel(DESK_WITHOUT_FLOW, PARTS, NO_ACTIVITY(DESK_WITHOUT_FLOW));
    expect(model.nodes.filter(isStart)).toHaveLength(10);
    for (const activity of [null, PLAIN_ACTIVITY()]) {
      const drawn = layoutFlow(layoutInput(flowModel(DESK_WITHOUT_FLOW, PARTS, activity)));
      expect(drawn.nodes.length).toBeGreaterThan(8);
    }
  });

  it('leaves out handovers of agents that the factory no longer has', () => {
    const gone: FactoryActivity = {
      ...PLAIN_ACTIVITY(),
      handovers: [{ from: 'somebody', to: 'qa', runs: 3 }],
    };
    expect(edges(flowModel(DESK_WITHOUT_FLOW, PARTS, gone), 'next')).toEqual([]);
  });
});

describe('the way of a ticket', () => {
  it('counts each stay once and takes the lines between them', () => {
    const model = flowModel(DESK, PARTS, null);
    const way = wayOf(DESK_TICKETS()[1]!);
    expect(way.slice(-4)).toEqual(['build', 'build-check', 'build', 'build-check']);
    expect([...edgesOfWay(model, way)]).toEqual([
      'spec>spec-check',
      'spec-check>spec-review',
      'spec-review>build',
      'build>build-check',
      'build-check<build',
    ]);
    // From Spec to Build there is no line, so none is claimed.
    expect(edgesOfWay(model, ['spec', 'build']).size).toBe(0);
  });

  it('names the line on which a ticket came to its step, and none for its first step', () => {
    const model = flowModel(DESK, PARTS, null);
    expect([...arrivals(model, [DESK_TICKETS()[1]!])]).toEqual(['build>build-check']);
    const { path } = DESK_TICKETS()[1]!;
    expect(arrivals(model, [{ path: path.slice(0, 1) }]).size).toBe(0);
  });

  it('leaves out runs whose step is not known', () => {
    const { path } = DESK_TICKETS().at(-1)!;
    expect(wayOf({ path })).toEqual([]);
  });
});
