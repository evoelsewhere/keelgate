// What the sandbox image list says about one image.

import type { SandboxImage } from '@keelgate/shared/api';

/** "sha256:1a2b3c4d5e6f" of a full digest. */
export const shortDigest = (digest: string) => digest.slice(0, 'sha256:'.length + 12);

/** Why the image cannot be changed here, or null for one added in the console. */
export function readOnlyReason(image: SandboxImage): string | null {
  if (image.origin === 'console') return null;
  return image.origin === 'builtin' ? 'Provided by the platform' : 'Change it in its file';
}

export const ORIGIN_LABEL: Record<NonNullable<SandboxImage['origin']>, string> = {
  builtin: 'Built in',
  file: 'File',
  console: 'Console',
};

export interface ImageState {
  status: 'healthy' | 'degraded' | 'error' | 'idle';
  label: string;
  /** Why, when there is something to say. */
  detail?: string;
}

/** The verdict, and then whether the host holds the image. */
export function imageState(image: SandboxImage): ImageState {
  if (!image.valid)
    return { status: 'error', label: 'Cannot be used', detail: image.problem ?? 'Not valid.' };
  if (image.warm) return { status: 'healthy', label: 'On the host' };
  if (image.download_error)
    return { status: 'degraded', label: 'Download failed', detail: image.download_error };
  return {
    status: 'idle',
    label: 'Not on the host',
    detail: image.warm_requested ? 'It is being downloaded.' : 'Downloaded when first used.',
  };
}
