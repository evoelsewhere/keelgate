/**
 * /api/skills/uploads: starts a preview from uploaded files.
 *
 * POST multipart/form-data, one part per file  201 { data: SkillDraft }
 *      400 { code: 'bad_request', message }  not a form
 *      413 { code: 'too_large', message }
 *      4xx { code, message }  skills-service's refusal, passed through
 *
 * src/proxy.ts leaves this route out: the proxy holds a request body in memory and cuts it at
 * 10 MB. The body goes on as a stream, and `withAuth` checks the session.
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { ApiError } from '@keelgate/server/api-error';
import { withAuth } from '@keelgate/server/route-helpers';
import { uploadSkillFiles } from '@keelgate/server/skills-client';

/** skills-service's limit: 32 MiB of files and room for the form around them. */
export const MAX_UPLOAD_BYTES = 34 * 1024 * 1024;

const tooLarge = () => new ApiError(413, 'too_large', 'The upload is over 32 MiB.');

export const POST = withAuth(async (req, session) => {
  const contentType = req.headers.get('content-type') ?? '';
  if (!contentType.startsWith('multipart/form-data') || !req.body) {
    throw new ApiError(400, 'bad_request', 'Send the files as multipart/form-data.');
  }
  if (Number(req.headers.get('content-length')) > MAX_UPLOAD_BYTES) throw tooLarge();

  // A request may leave out its length, so the bytes are counted as they pass.
  let received = 0;
  let over = false;
  const counted = req.body.pipeThrough(
    new TransformStream<Uint8Array, Uint8Array>({
      transform(chunk, controller) {
        received += chunk.byteLength;
        if (received > MAX_UPLOAD_BYTES) {
          over = true;
          controller.error(tooLarge());
        } else {
          controller.enqueue(chunk);
        }
      },
    }),
  );
  try {
    const draft = await uploadSkillFiles(session.accessToken, contentType, counted);
    return NextResponse.json({ data: draft }, { status: 201 });
  } catch (err) {
    // fetch reports a failed body as its own error.
    throw over ? tooLarge() : err;
  }
});
