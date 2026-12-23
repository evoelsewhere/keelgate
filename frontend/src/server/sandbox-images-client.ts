/** The sandbox image routes of keelgate-agents. Server-side only. */
import 'server-only';

import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type {
  SandboxImageCheck,
  SandboxImageRequest,
  SandboxImagesResponse,
  SandboxImageWritten,
} from '@keelgate/shared/api';

/** A write reads the image from its registry, which may take up to 30 seconds. */
const REGISTRY_TIMEOUT_MS = 40_000;

const IMAGES = '/api/v1/sandbox-images';

export async function listImages(accessToken: string): Promise<SandboxImagesResponse> {
  const body = await agentsRequest<SandboxImagesResponse>(IMAGES, accessToken);
  return {
    sandbox_images: body?.sandbox_images ?? [],
    api_authoring: body?.api_authoring ?? true,
  };
}

const write = <T>(accessToken: string, path: string, method: string, body?: unknown) =>
  agentsRequest<T>(path, accessToken, { method, body, timeoutMs: REGISTRY_TIMEOUT_MS });

export const createImage = (accessToken: string, body: SandboxImageRequest) =>
  write<SandboxImageWritten>(accessToken, IMAGES, 'POST', body);

export const checkImageReference = (accessToken: string, body: SandboxImageRequest) =>
  write<SandboxImageCheck>(accessToken, `${IMAGES}/check`, 'POST', body);

export const updateImage = (accessToken: string, name: string, body: SandboxImageRequest) =>
  write<SandboxImageWritten>(accessToken, `${IMAGES}/${segment(name)}`, 'PATCH', body);

export const recheckImage = (accessToken: string, name: string) =>
  write<SandboxImageWritten>(accessToken, `${IMAGES}/${segment(name)}/check`, 'POST');

export const deleteImage = (accessToken: string, name: string) =>
  write<void>(accessToken, `${IMAGES}/${segment(name)}`, 'DELETE');
