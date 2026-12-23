/** The files a person drops or chooses, with their paths, as an upload sends them. */

export interface UploadFile {
  file: File;
  /** The path in the dropped folder, or the file's name. */
  path: string;
}

/** skills-service reads at most this much. */
export const MAX_UPLOAD_SIZE = 32 * 1024 * 1024;
const MAX_UPLOAD_FILES = 5000;

/** Folders and files that skills-service skips, so they are not sent. */
const SKIPPED_FOLDERS = new Set(['__pycache__', 'node_modules', '.git', '__MACOSX']);
const SKIPPED_FILES = new Set(['.DS_Store', 'Thumbs.db', 'desktop.ini']);

const skipped = (path: string) => {
  const parts = path.split('/');
  const name = parts.pop()!;
  return SKIPPED_FILES.has(name) || parts.some((p) => SKIPPED_FOLDERS.has(p));
};

/** The files of a file input, with the folder paths of a folder input. */
export function chosenFiles(files: ArrayLike<File>): UploadFile[] {
  return Array.from(files, (file) => ({ file, path: file.webkitRelativePath || file.name }));
}

const readEntries = (reader: FileSystemDirectoryReader) =>
  new Promise<FileSystemEntry[]>((resolve, reject) => reader.readEntries(resolve, reject));

async function walk(entry: FileSystemEntry, path: string, out: UploadFile[]): Promise<void> {
  // One past the limit is enough to refuse the upload.
  if (out.length > MAX_UPLOAD_FILES) return;
  if (entry.isFile) {
    if (skipped(path)) return;
    const file = await new Promise<File>((resolve, reject) =>
      (entry as FileSystemFileEntry).file(resolve, reject),
    );
    out.push({ file, path });
    return;
  }
  if (SKIPPED_FOLDERS.has(entry.name)) return;
  const reader = (entry as FileSystemDirectoryEntry).createReader();
  // A reader answers in batches, and with none when it is done.
  for (;;) {
    const batch = await readEntries(reader);
    if (batch.length === 0) return;
    for (const child of batch) await walk(child, `${path}/${child.name}`, out);
  }
}

/** The files of a drop, folders read through with their relative paths. */
export async function droppedFiles(transfer: DataTransfer): Promise<UploadFile[]> {
  // The entries are read before the first await: the transfer empties after the event.
  const entries = Array.from(transfer.items ?? [], (item) => item.webkitGetAsEntry?.()).filter(
    (entry): entry is FileSystemEntry => !!entry,
  );
  if (entries.length === 0) return chosenFiles(transfer.files);
  const out: UploadFile[] = [];
  for (const entry of entries) await walk(entry, entry.name, out);
  return out;
}

/** What can be sent of the files, or why nothing can. */
export function uploadable(files: UploadFile[]): { files: UploadFile[] } | { problem: string } {
  const kept = files.filter((f) => !skipped(f.path));
  if (kept.length === 0) return { problem: 'There is no file to upload.' };
  if (kept.length > MAX_UPLOAD_FILES) {
    return { problem: `An upload holds at most ${MAX_UPLOAD_FILES.toLocaleString('en')} files.` };
  }
  const size = kept.reduce((sum, f) => sum + f.file.size, 0);
  if (size > MAX_UPLOAD_SIZE) return { problem: 'An upload holds at most 32 MiB.' };
  return { files: kept };
}
