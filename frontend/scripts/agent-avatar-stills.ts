/**
 * Draws the still agent avatars once, at build time, so a page that shows only stills ships about a
 * kilobyte a shape instead of the 26 KB (gzipped) renderer. The drawings are the library's own flat
 * frames; `agent-avatar-stills.test.ts` fails when the checked-in file is not what it draws.
 *
 * Run after changing the shapes or upgrading `open-bot-avatar`:
 *
 *   node scripts/agent-avatar-stills.ts
 */
import { writeFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { avatarFrame, getExample } from 'open-bot-avatar';

/**
 * The library's example shapes an agent can get. The barbell is left out: its seven plates merge
 * into a block below 32px, the size most avatars are drawn at.
 */
const SHAPES = ['controller', 'mug', 'lightbulb', 'chat', 'sprout', 'watering-can'];
/** `done` rests in the same pose as `idle`, so it is drawn from that one. */
const STATES = ['idle', 'thinking', 'working', 'waiting', 'blocked'] as const;

const OUTPUT = fileURLToPath(
  new URL('../src/components/agent-avatar-stills.json', import.meta.url),
);

const round = (n: number) => Math.round(n * 1000) / 1000;
type Matrix = readonly [number, number, number, number, number, number];
const matrix = (m: Matrix) => `matrix(${m.map(round).join(' ')})`;

/** Every shape in every pose: the root transform, the filled outlines and the eyes, back to front. */
export function buildStills() {
  return Object.fromEntries(
    SHAPES.map((id) => {
      const definition = getExample(id);
      if (!definition) throw new Error(`open-bot-avatar has no example "${id}"`);
      const poses = STATES.map((state) => {
        const frame = avatarFrame(definition, { state, depth: 0, reducedMotion: true });
        const outlines = new Map(frame.paths.map((p) => [p.id, p]));
        const parts = frame.shapes.map((shape) => {
          const m = matrix(shape.matrix);
          if (shape.kind === 'slice') {
            const outline = outlines.get(shape.path)!;
            return { m, d: outline.d, ...(outline.evenOdd && { evenOdd: true }) };
          }
          if (shape.kind !== 'eye') throw new Error(`${id} ${state}: a still has no ribbons`);
          const { mark } = shape;
          if (mark.shape === 'arc') throw new Error(`${id} ${state}: a still has no happy eyes`);
          return mark.shape === 'path'
            ? { m, eye: { d: mark.d } }
            : {
                m,
                eye: {
                  x: round(mark.x),
                  y: round(mark.y),
                  w: round(mark.width),
                  h: round(mark.height),
                  r: round(mark.radius),
                },
              };
        });
        return [state, { root: matrix(frame.root), parts }];
      });
      return [id, Object.fromEntries(poses)];
    }),
  );
}

if (process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href) {
  writeFileSync(OUTPUT, `${JSON.stringify(buildStills(), null, 2)}\n`);
}
