/**
 * Display helpers for environments and their sandbox images, shared by the
 * environments and agents features.
 */

import type { EnvironmentSize, SandboxImage } from '@keelgate/shared/api';

/** The SandboxImage of the keelgate base image, present in every tenant. */
export const BASE_IMAGE_NAME = 'keelgate-base';

/**
 * Why an environment's image cannot start a sandbox, or null when it can. A
 * null image list means the list did not load, and nothing is reported.
 */
export function imageProblem(sandboxImage: string, images: SandboxImage[] | null): string | null {
  if (images === null) return null;
  const image = images.find((i) => i.name === sandboxImage);
  if (!image) return 'Not registered in this tenant.';
  if (!image.valid) return image.problem || 'Not valid.';
  return null;
}

const SIZE_UNITS: Record<string, string> = { Mi: 'MB', Gi: 'GB', Ti: 'TB' };

/** "8Gi" reads as "8 GB"; a quantity in another unit stays as it was saved. */
const amount = (quantity: string) =>
  quantity.replace(
    /^([0-9.]+)(Mi|Gi|Ti)$/,
    (_, n: string, unit: string) => `${n} ${SIZE_UNITS[unit]}`,
  );

/** "500m" of CPU is half a CPU. */
const cpus = (cpu: string) => (/^\d+m$/.test(cpu) ? String(Number(cpu.slice(0, -1)) / 1000) : cpu);

/** An environment's size in words: "4 CPU, 8 GB, 20 GB disk". */
export function sizeLabel(size: EnvironmentSize): string {
  return [
    size.cpu && `${cpus(size.cpu)} CPU`,
    size.memory && amount(size.memory),
    size.disk && `${amount(size.disk)} disk`,
  ]
    .filter(Boolean)
    .join(', ');
}

/** The agents service accepts a new environment slug when it is a DNS-1123 label. */
const SLUG_LABEL = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/;

/** Why a new environment's slug would be rejected, or null when it is valid. */
export function slugProblem(slug: string): string | null {
  if (!slug) return 'Enter a slug.';
  if (slug.length > 63) return 'Use at most 63 characters.';
  if (!SLUG_LABEL.test(slug)) return 'Use lowercase letters, digits and hyphens.';
  return null;
}
