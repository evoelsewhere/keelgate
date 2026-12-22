// Stands in for policy/_actions/tenant-budget.ts in Storybook. The real module is a server action
// file whose import chain reaches `server-only`, which throws when bundled for the browser.
type Result<T> = { ok: true; data: T } | { ok: false; status: number; message: string };

const unavailable = <T>(): Result<T> => ({
  ok: false,
  status: 503,
  message: 'Not available in Storybook.',
});

export async function upsertTenantBudgetAction(): Promise<Result<never>> {
  return unavailable();
}
export async function deleteTenantBudgetAction(): Promise<Result<void>> {
  return unavailable();
}
