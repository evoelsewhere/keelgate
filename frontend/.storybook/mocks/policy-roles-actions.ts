// Stands in for policy/_actions/roles.ts in Storybook. The real module is a server action file
// whose import chain reaches `server-only`, which throws when bundled for the browser.
type Result<T> = { ok: true; data: T } | { ok: false; status: number; message: string };

const unavailable = <T>(): Result<T> => ({
  ok: false,
  status: 503,
  message: 'Not available in Storybook.',
});

export async function upsertRoleAction(): Promise<Result<never>> {
  return unavailable();
}
export async function createRoleAction(): Promise<Result<never>> {
  return unavailable();
}
export async function updateRoleBudgetAction(): Promise<Result<never>> {
  return unavailable();
}
export async function deleteRoleAction(): Promise<Result<void>> {
  return unavailable();
}
