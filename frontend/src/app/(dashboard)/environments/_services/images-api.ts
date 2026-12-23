// Client-side calls to the /api/agents/sandbox-images BFF routes. Never throws.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest, type WriteFailure } from '@keelgate/lib/write-request';
import type {
  SandboxImageCheck,
  SandboxImageRequest,
  SandboxImagesResponse,
  SandboxImageWritten,
} from '@keelgate/shared/api';

const MESSAGES: Record<string, string> = {
  api_authoring_disabled: 'Sandbox images in this organization are managed in files.',
  managed_by_resource: 'This image is not managed in the console.',
  conflict: 'Someone else changed this image. What you typed is kept.',
};

/** Words for the refusals the server states less well; the rest of its messages are shown. */
export const imageFailure = (failure: WriteFailure) => MESSAGES[failure.code] ?? failure.message;

export const readImages = () =>
  writeRequest<SandboxImagesResponse>('GET', ApiRoute.sandboxImages.list());

export const checkImage = (body: SandboxImageRequest) =>
  writeRequest<SandboxImageCheck>('POST', ApiRoute.sandboxImages.check(), body);

export const addImage = (body: SandboxImageRequest) =>
  writeRequest<SandboxImageWritten>('POST', ApiRoute.sandboxImages.list(), body);

export const changeImage = (name: string, body: SandboxImageRequest) =>
  writeRequest<SandboxImageWritten>('PATCH', ApiRoute.sandboxImages.detail(name), body);

export const checkImageAgain = (name: string) =>
  writeRequest<SandboxImageWritten>('POST', ApiRoute.sandboxImages.recheck(name));

export const removeImage = (name: string) =>
  writeRequest<undefined>('DELETE', ApiRoute.sandboxImages.detail(name));
