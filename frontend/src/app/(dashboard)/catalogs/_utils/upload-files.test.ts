import { describe, expect, it } from 'vitest';
import { droppedFiles, MAX_UPLOAD_SIZE, uploadable } from './upload-files';

const file = (name: string, size = 1) => {
  const f = new File(['x'], name);
  Object.defineProperty(f, 'size', { value: size });
  return f;
};

const fileEntry = (name: string) =>
  ({ isFile: true, name, file: (done: (f: File) => void) => done(file(name)) }) as unknown;

/** A folder whose reader answers one entry a batch, as browsers answer in batches. */
const folder = (name: string, children: unknown[]) =>
  ({
    isFile: false,
    name,
    createReader: () => {
      const left = [...children];
      return { readEntries: (done: (e: unknown[]) => void) => done(left.splice(0, 1)) };
    },
  }) as unknown;

const drop = (...entries: unknown[]) =>
  ({
    items: entries.map((entry) => ({ webkitGetAsEntry: () => entry })),
    files: [],
  }) as unknown as DataTransfer;

describe('droppedFiles', () => {
  it('reads a folder through, with relative paths and without packaging folders', async () => {
    const files = await droppedFiles(
      drop(
        folder('pdf', [
          fileEntry('SKILL.md'),
          fileEntry('.DS_Store'),
          folder('scripts', [fileEntry('fill.py')]),
          folder('node_modules', [fileEntry('index.js')]),
        ]),
      ),
    );

    expect(files.map((f) => f.path)).toEqual(['pdf/SKILL.md', 'pdf/scripts/fill.py']);
  });

  it('takes the files of a drop without entries', async () => {
    const zip = file('skills.zip');

    expect(await droppedFiles({ items: [], files: [zip] } as unknown as DataTransfer)).toEqual([
      { file: zip, path: 'skills.zip' },
    ]);
  });
});

describe('uploadable', () => {
  it('refuses nothing, too much and too many', () => {
    expect(uploadable([])).toEqual({ problem: 'There is no file to upload.' });
    expect(uploadable([{ file: file('a.zip', MAX_UPLOAD_SIZE + 1), path: 'a.zip' }])).toEqual({
      problem: 'An upload holds at most 32 MiB.',
    });
    const many = Array.from({ length: 5001 }, (_, i) => ({ file: file(`${i}`), path: `s/${i}` }));
    expect(uploadable(many)).toEqual({ problem: 'An upload holds at most 5,000 files.' });
  });
});
