/**
 * A change sent from the browser to a BFF route. A password goes only into the request body and is
 * removed from any error text before that text is shown.
 */

export interface WriteFailure {
  ok: false;
  status: number;
  code: string;
  message: string;
  details: Record<string, unknown>;
}

export type WriteResult<T> = { ok: true; data: T } | WriteFailure;

/** The server writes its messages as Go errors, in lower case. */
const sentence = (message: string) =>
  /^[a-z]+\s/.test(message) ? message.charAt(0).toUpperCase() + message.slice(1) : message;

export async function writeRequest<T>(
  method: string,
  url: string,
  body?: object,
): Promise<WriteResult<T>> {
  let res: Response;
  try {
    res = await fetch(url, {
      method,
      cache: 'no-store',
      ...(body && {
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      }),
    });
  } catch {
    return {
      ok: false,
      status: 0,
      code: '',
      message: 'The server was not reached. Try again.',
      details: {},
    };
  }
  if (res.status === 204) return { ok: true, data: undefined as T };
  const payload = (await res.json().catch(() => null)) as {
    code?: string;
    message?: string;
    details?: Record<string, unknown>;
  } | null;
  if (res.ok && payload) return { ok: true, data: payload as T };

  let message = sentence(payload?.message || `Request failed (${res.status}). Try again.`);
  const password = (body as { password?: unknown } | undefined)?.password;
  if (typeof password === 'string' && password)
    message = message.split(password).join('[redacted]');
  return {
    ok: false,
    status: res.status,
    code: payload?.code ?? '',
    message,
    details: payload?.details ?? {},
  };
}
