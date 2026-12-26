/**
 * E2E: the library and the skill page against skills-upstream.mjs, which stands in for skills-service
 * behind the real Server Components and the real /api/skills BFF routes.
 */
import { test, expect, type Page } from '@playwright/test';
import { injectSessionCookie } from './fixtures';
import { BROKEN, PARTNER, TEAM } from './skills-fixtures';

const rows = (page: Page) => page.getByRole('row', { name: /^Open / });
const search = (page: Page) => page.getByRole('searchbox', { name: 'Search skills and plugins' });

/** Picks one choice of a filter's menu. */
async function choose(page: Page, menu: RegExp, choice: string | RegExp) {
  await page.getByRole('button', { name: menu }).click();
  await page.getByRole('menuitemradio', { name: choice }).click();
}

test.beforeEach(async ({ context }) => {
  await injectSessionCookie(context);
});

test('the library lists skills and plugins in title order, ten a page, and names the source it left out', async ({
  page,
}) => {
  await page.goto('/catalogs');

  await expect(rows(page)).toHaveCount(10);
  await expect(rows(page).first()).toHaveAccessibleName('Open Café notes');
  await expect(rows(page).nth(4)).toHaveAccessibleName('Open Release kit');
  await expect(page.getByText('1–10 of 33', { exact: true })).toBeVisible();
  await expect(page.getByText(`${BROKEN.repository} did not load`, { exact: true })).toBeVisible();
});

test('every page together shows each skill and plugin once', async ({ page }) => {
  const names: (string | null)[] = [];
  for (const [n, count] of [10, 10, 10, 3].entries()) {
    await page.goto(`/catalogs?page=${n + 1}`);
    await expect(rows(page)).toHaveCount(count);
    names.push(
      ...(await rows(page).evaluateAll((all) => all.map((row) => row.getAttribute('aria-label')))),
    );
  }
  expect(new Set(names).size).toBe(33);
});

test('the URL holds the source, search and page, and Back from a skill restores them', async ({
  page,
}) => {
  await page.goto('/catalogs');

  await choose(page, /^Filter by source/, new RegExp(`^${TEAM.repository}`));
  await expect(page).toHaveURL(`/catalogs?source=${TEAM.slug}`);
  await search(page).fill('review');
  await expect(page).toHaveURL(`/catalogs?source=${TEAM.slug}&search=review`);
  await expect(page.getByText('1–10 of 28', { exact: true })).toBeVisible();

  await page.getByRole('button', { name: 'Next page' }).click();
  await expect(page).toHaveURL(`/catalogs?source=${TEAM.slug}&search=review&page=2`);
  await expect(page.getByText('11–20 of 28', { exact: true })).toBeVisible();

  await rows(page).first().click();
  await expect(page).toHaveURL(
    `/catalogs/skills/${TEAM.slug}/skills/review-11?source=${TEAM.slug}&search=review&page=2`,
  );
  await expect(
    page.getByRole('main').getByRole('link', { name: 'Library', exact: true }),
  ).toHaveAttribute('href', `/catalogs?source=${TEAM.slug}&search=review&page=2`);

  await page.goBack();
  await expect(page).toHaveURL(`/catalogs?source=${TEAM.slug}&search=review&page=2`);
  await expect(page.getByText('11–20 of 28', { exact: true })).toBeVisible();

  await page.reload();
  await expect(page.getByText('11–20 of 28', { exact: true })).toBeVisible();
});

test('the addresses from before the library still lead somewhere', async ({ page }) => {
  await page.goto('/catalogs?tab=plugins');
  await expect(page).toHaveURL('/catalogs?type=plugins');
  const main = page.getByRole('main');
  await expect(main.getByText('1 plugin', { exact: true })).toBeVisible();

  await page.goto(`/catalogs?marketplace=${PARTNER.slug}`);
  await expect(main.getByText('2 skills', { exact: true })).toBeVisible();

  await page.goto('/skills?tab=sources');
  await expect(page).toHaveURL('/catalogs/sources');
  await expect(page.getByRole('heading', { name: 'Sources', level: 1 })).toBeVisible();
  await page.getByRole('main').getByRole('link', { name: 'Library', exact: true }).click();
  await expect(page).toHaveURL('/catalogs');
  await expect(rows(page)).toHaveCount(10);
});

test('the sidebar leads back to the whole library, and to the bundles and back', async ({
  page,
}) => {
  await page.route('**/api/auth/session', (route) =>
    route.fulfill({ json: { permissions: { scopes: ['skills:read'] } } }),
  );
  await page.goto('/catalogs');
  await page.getByRole('button', { name: /^Plugins/ }).click();
  await expect(rows(page)).toHaveCount(1);

  await page.getByRole('link', { name: 'Bundles' }).click();
  await expect(page.getByRole('heading', { name: 'Bundles', level: 1 })).toBeVisible();
  await page.getByRole('link', { name: 'Library' }).click();
  await expect(rows(page)).toHaveCount(1);

  await page.getByRole('link', { name: 'Skills & plugins' }).click();
  await expect(page).toHaveURL('/catalogs');
  await expect(rows(page)).toHaveCount(10);
});

test('a favourited skill shows among the favourites', async ({ page, context }) => {
  // Its own session token gives it a preferences document no other test writes.
  await context.clearCookies();
  await injectSessionCookie(context, `favourites-${Date.now()}`);
  await page.goto(`/catalogs?source=${PARTNER.slug}`);

  await page.getByRole('button', { name: 'Add to favourites' }).last().click();
  const favourites = page.waitForResponse((res) => res.url().includes('favourites=1'));
  await choose(page, /^Filter by source/, /^All sources/);
  await choose(page, /^Filter by use/, 'Your favourites');
  expect((await (await favourites).json()).data.total).toBe(1);
  await expect(page).toHaveURL('/catalogs?favourites=1');

  // The server render reads the stored favourites: a reload proves they were saved.
  await page.reload();
  const library = page.getByRole('main');
  await expect(library.getByText('1 skill', { exact: true })).toBeVisible();
  await expect(library.getByText('Linter', { exact: true })).toBeVisible();
});

test('a source that did not load says so, with a retry and no guess that it is empty', async ({
  page,
}) => {
  await page.goto(`/catalogs?source=${BROKEN.slug}`);

  await expect(page.getByText(`${BROKEN.repository} did not load`, { exact: true })).toBeVisible();
  await expect(page.getByText('Its skills are missing from this list.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
  await expect(page.getByText('Nothing matches')).toHaveCount(0);
});

test('a skill page renders SKILL.md, loads another file on click and names its source', async ({
  page,
}) => {
  await page.goto(`/catalogs/skills/${TEAM.slug}/skills/pdf`);

  // SKILL.md, shown below, has a heading with the same words.
  await expect(page.getByRole('heading', { name: 'PDF Processing Guide', level: 1 })).toBeVisible();
  await expect(page.getByText('Use pdf when the job needs it.')).toBeVisible();
  // The Details card names the source: repository, commit and folder.
  await expect(page.getByRole('link', { name: TEAM.repository })).toBeVisible();
  await expect(page.getByText(TEAM.commit!.slice(0, 7), { exact: true }).first()).toBeVisible();
  await expect(page.getByRole('link', { name: 'skills/pdf' })).toHaveAttribute(
    'href',
    `https://github.com/${TEAM.repository}/tree/${TEAM.commit}/skills/pdf`,
  );

  await page.getByRole('tab', { name: 'Files' }).click();
  await page.getByRole('treeitem', { name: /notes\.md/ }).click();
  await expect(page.getByText('Notes for pdf.')).toBeVisible();

  await page.getByRole('main').getByRole('link', { name: 'Library', exact: true }).click();
  await expect(page).toHaveURL('/catalogs');
});

test('a skill whose folder needs encoding opens from its row', async ({ page }) => {
  await page.goto(`/catalogs?source=${PARTNER.slug}`);

  await rows(page).filter({ hasText: 'Café notes' }).click();

  await expect(page).toHaveURL(
    `/catalogs/skills/${PARTNER.slug}/tools/caf%C3%A9%20notes?source=${PARTNER.slug}`,
  );
  // The first visit compiles the skill route in the dev server, which can take a while.
  await expect(page.getByRole('heading', { name: 'Café notes', level: 1 })).toBeVisible({
    timeout: 20_000,
  });
});

test('a created bundle and its picked skill survive a server reload', async ({ page, context }) => {
  await context.clearCookies();
  await injectSessionCookie(context, `bundles-${Date.now()}`);
  await page.route('**/api/auth/session', (route) =>
    route.fulfill({ json: { permissions: { scopes: ['skills:read', 'skills:bundles:write'] } } }),
  );
  await page.goto('/catalogs?tab=bundles');
  await page.getByRole('button', { name: 'New bundle' }).click();
  await page.getByPlaceholder('Report writing').fill('Team reports');
  const next = page.getByRole('button', { name: /Continue/ });
  await next.click();
  // The checkbox's own input is hidden under its box, so press the row as a person does.
  await page.getByText('PDF Processing Guide', { exact: true }).click();
  await expect(page.getByRole('checkbox', { name: 'PDF Processing Guide' })).toBeChecked();
  await next.click();
  await page.getByRole('button', { name: 'Create bundle' }).click();
  await expect(page).toHaveURL('/catalogs/bundles/team-reports', { timeout: 20_000 });
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Team reports' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'PDF Processing Guide' })).toBeVisible();
});
