// Draws the agents of the landing page once, as the console does (frontend/scripts/agent-avatar-stills.ts):
// `node scripts/avatars.mjs` writes src/data/avatars.json. The shapes are the examples of open-bot-avatar (MIT).
import { writeFileSync } from 'node:fs';
import { avatarFrame, getExample } from 'open-bot-avatar';

const SHAPES = ['controller', 'mug', 'lightbulb', 'chat', 'sprout', 'watering-can'];
const round = (n) => Math.round(n * 100) / 100;
const matrix = (m) => `matrix(${m.map(round).join(' ')})`;

const stills = Object.fromEntries(
  SHAPES.map((id) => {
    const frame = avatarFrame(getExample(id), { state: 'idle', depth: 0, reducedMotion: true });
    const outlines = new Map(frame.paths.map((p) => [p.id, p]));
    const parts = frame.shapes.map((shape) => {
      const m = matrix(shape.matrix);
      if (shape.kind === 'slice') return { m, d: outlines.get(shape.path).d };
      const { mark } = shape;
      return { m, eye: [mark.x, mark.y, mark.width, mark.height, mark.radius].map(round) };
    });
    return [id, { root: matrix(frame.root), parts }];
  }),
);
writeFileSync(new URL('../src/data/avatars.json', import.meta.url), `${JSON.stringify(stills, null, 1)}\n`);
