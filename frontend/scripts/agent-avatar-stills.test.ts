// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { renderAvatarSvg, getExample } from 'open-bot-avatar';
import checkedIn from '../src/components/agent-avatar-stills.json';
import { buildStills } from './agent-avatar-stills';

describe('agent avatar stills', () => {
  it('are what the installed open-bot-avatar draws; run scripts/agent-avatar-stills.ts if not', () => {
    expect(checkedIn).toEqual(buildStills());
  });

  it('rests a done agent in the idle pose, which is why done has no drawing of its own', () => {
    for (const shape of Object.keys(checkedIn)) {
      const draw = (state: 'idle' | 'done') =>
        renderAvatarSvg(getExample(shape)!, { state, depth: 0, reducedMotion: true });
      expect(draw('done'), shape).toBe(draw('idle'));
    }
  });
});
