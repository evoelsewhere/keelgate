import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { renderToString } from 'react-dom/server';
import { RUN_STATE_DISPLAY } from './run-state';
import { AgentAvatar } from './agent-avatar';
import { AGENT_AVATAR_STATE, RUN_AVATAR_STATE, agentAvatarLook } from './agent-avatar-look';

const { mountAvatar, update, destroy } = vi.hoisted(() => {
  const update = vi.fn();
  const destroy = vi.fn();
  return { update, destroy, mountAvatar: vi.fn(() => ({ update, destroy })) };
});
vi.mock('open-bot-avatar/dom', () => ({ mountAvatar }));

const root = (c: HTMLElement) => c.querySelector('[data-slot="agent-avatar"]') as HTMLElement;

function reduceMotion(reduce: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) =>
      ({
        matches: query.includes('reduced-motion') && reduce,
        addEventListener: () => {},
        removeEventListener: () => {},
      }) as unknown as MediaQueryList,
  );
}

beforeEach(() => {
  vi.stubGlobal('IntersectionObserver', class {});
  reduceMotion(false);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  mountAvatar.mockClear();
  update.mockClear();
  destroy.mockClear();
});

describe('agentAvatarLook', () => {
  it('is fixed for a slug, so a change to the derivation is a deliberate one', () => {
    expect(agentAvatarLook('code-reviewer')).toEqual({
      shape: 'controller',
      color: '--color-avatar-3',
    });
    expect(agentAvatarLook('triage-bot')).toEqual({
      shape: 'lightbulb',
      color: '--color-avatar-6',
    });
  });

  it('uses every shape and colour, about evenly', () => {
    const looks = Array.from({ length: 3600 }, (_, i) => agentAvatarLook(`agent-${i}`));
    const counts = new Map<string, number>();
    for (const { shape, color } of looks) {
      counts.set(`${shape} ${color}`, (counts.get(`${shape} ${color}`) ?? 0) + 1);
    }
    expect(counts.size).toBe(36);
    // 100 each on average.
    expect(Math.min(...counts.values())).toBeGreaterThan(60);
    expect(Math.max(...counts.values())).toBeLessThan(140);
  });
});

describe('state tables', () => {
  it('cover every run state the console names', () => {
    expect(Object.keys(RUN_AVATAR_STATE).sort()).toEqual(Object.keys(RUN_STATE_DISPLAY).sort());
  });

  it('wait on a person when idle and block on a failure or a spent budget', () => {
    expect(RUN_AVATAR_STATE.idle).toBe('waiting');
    expect(RUN_AVATAR_STATE.failed).toBe('blocked');
    expect(RUN_AVATAR_STATE.budget_exhausted).toBe('blocked');
    expect(AGENT_AVATAR_STATE.active).toBe('idle');
  });
});

describe('AgentAvatar', () => {
  it('draws on the server, in the token colour, without the renderer', () => {
    const html = renderToString(<AgentAvatar slug="code-reviewer" size={32} />);
    expect(html).toContain('fill="var(--color-avatar-3)"');
    expect(html).toContain('var(--color-avatar-ink)');
    expect(mountAvatar).not.toHaveBeenCalled();
  });

  it('is decorative beside a name, and an image when it stands alone', () => {
    const { container, unmount } = render(<AgentAvatar slug="coder" size={20} />);
    expect(root(container)).toHaveAttribute('aria-hidden', 'true');
    expect(screen.queryByRole('img')).toBeNull();
    unmount();
    render(<AgentAvatar slug="coder" size={20} label="Coder" />);
    expect(screen.getByRole('img', { name: 'Coder' })).toBeInTheDocument();
  });

  it('stays still in a list and moves only while pointed at', async () => {
    const { container } = render(
      <>
        <AgentAvatar slug="coder" size={20} />
        <AgentAvatar slug="triage-bot" size={20} />
      </>,
    );
    expect(mountAvatar).not.toHaveBeenCalled();
    fireEvent.mouseEnter(root(container));
    await waitFor(() => expect(mountAvatar).toHaveBeenCalledTimes(1));
    fireEvent.mouseLeave(root(container));
    await waitFor(() => expect(destroy).toHaveBeenCalledTimes(1));
  });

  it('moves when live, follows its state and lets go when it leaves', async () => {
    const { rerender, unmount } = render(
      <AgentAvatar slug="coder" size={48} state="working" live />,
    );
    await waitFor(() => expect(mountAvatar).toHaveBeenCalledTimes(1));
    expect(mountAvatar).toHaveBeenCalledWith(
      expect.any(HTMLElement),
      expect.objectContaining({ state: 'working', label: '' }),
    );
    rerender(<AgentAvatar slug="coder" size={48} state="waiting" live />);
    expect(update).toHaveBeenCalledWith({ state: 'waiting', mood: 'neutral' });
    unmount();
    expect(destroy).toHaveBeenCalled();
  });

  it('never moves under reduced motion', async () => {
    reduceMotion(true);
    const { container } = render(<AgentAvatar slug="coder" size={48} state="working" live />);
    fireEvent.mouseEnter(root(container));
    await Promise.resolve();
    expect(mountAvatar).not.toHaveBeenCalled();
    expect(container.querySelector('svg')).toBeInTheDocument();
  });
});
