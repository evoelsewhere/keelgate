# The website of keelgate

The landing page at `/` and the documentation at `/docs` of <https://keelgate.evoelsewhere.asia>. The path `/demo` belongs to the demo of the console, which is built elsewhere and copied into the finished site.

It is a static site made with [Astro](https://astro.build) and [Starlight](https://starlight.astro.build). Any static host can serve the result.

## Work on it

You need Node 24 and pnpm 10.

```bash
cd website
pnpm install
pnpm dev
```

| Command | What it does |
| --- | --- |
| `pnpm build` | Writes the site to `dist` |
| `pnpm preview` | Serves `dist`. The search works only there |
| `pnpm type-check` | Checks the types |
| `pnpm check` | Checks `dist`: links and their parts, metadata, the words, the colours. `--outside` also looks up addresses of other sites |
| `pnpm check:browser` | Opens every page in Chrome at 375, 768, 1280 and 1920 pixels, light and dark: sideways scroll, accessibility with axe, keyboard and search. With addresses, such as `/docs/`, it opens those alone |
| `pnpm screens /docs/` | Writes pictures of a page to `.shots` |
| `pnpm add-demo` | Puts the demo into `dist` |

[`website.yml`](../.github/workflows/website.yml) runs the checks for a pull request.

## Where things are

| Path | Holds |
| --- | --- |
| `src/content/docs/docs` | The pages of the documentation. The sidebar is in `astro.config.mjs` |
| `src/pages/index.astro` | The landing page |
| `src/data/line.ts` | The stations of its factory, and what happens to the ticket |
| `src/styles/tokens.css` | The colours, which are those of the console |
| `src/assets/console` | Pictures of the console |

The documentation is written against the code. Check a claim there before you write it, and say nothing that the code does not do. The list of MCP tools is read from the code when the site is built.

## Pictures

- **The console** (`src/assets/console`): stories of its Storybook, in which every name and number is invented. Run `pnpm storybook` in `frontend`, then `node scripts/console-shots.mjs`.
- **The agents** (`src/data/avatars.json`): `node scripts/avatars.mjs` draws them with [open-bot-avatar](https://github.com/DominikScholz/open-bot-avatar) (MIT), as the console does.
- **The picture for links** (`public/social.png`): `node scripts/social.mjs`.
- **Logos and the diagram of the architecture** come from `.github/assets`.

The font is [Geist](https://github.com/vercel/geist-font), under the SIL Open Font License. Its text is in `public/licenses`.

## The demo

`pnpm add-demo <folder>` copies a finished demo to `dist/demo`, after `pnpm build`. Without a folder it reads `demo.json`, which belongs to the demo, builds it from the root of the repository and copies what it wrote:

```json
{"build": "the command that builds the demo", "folder": "path/to/its/output"}
```

The demo must be made for the path `/demo`: a folder with an `index.html`, no address that begins at the root of the site, and a page for each address or addresses behind a `#`, since a static host knows no routes. It has no `404.html` of its own.

`WITHOUT_DEMO=1 pnpm build` makes a site that does not link to `/demo`.

## Publish it

[`website-deploy.yml`](../.github/workflows/website-deploy.yml) publishes `main` to GitHub Pages when a person starts it: **Actions**, **Website deploy**, **Run workflow**. A merge publishes nothing. It fails while the demo is chosen and `demo.json` is missing.

### Once, before the first time

1. In the settings of the repository, under **Pages**, set the source to **GitHub Actions**.
2. At the DNS of the domain, add this record. With Cloudflare, set it to **DNS only**, so that GitHub can get the certificate.

   | Type | Name | Value |
   | --- | --- | --- |
   | `CNAME` | `keelgate` | `evoelsewhere.github.io` |

3. Under **Pages**, enter `keelgate.evoelsewhere.asia` as the custom domain. When the certificate is there, turn on **Enforce HTTPS**.
4. Run the workflow, and open the site.

It is wise to [verify the domain](https://docs.github.com/en/pages/configuring-a-custom-domain-for-your-github-pages-site/verifying-your-custom-domain-for-github-pages) for the organization, so that nobody else can use it on GitHub Pages.

A name with a `CNAME` record can have no other record. Mail to addresses at `keelgate.evoelsewhere.asia` needs an `MX` record there. To have both, use the `A` and `AAAA` records of GitHub Pages in place of the `CNAME`.

### Go back

Run the workflow of an older commit again: **Actions**, **Website deploy**, the run, **Re-run all jobs**. GitHub allows it for 30 days. After that, revert the change on `main` and run it anew.

### Another host

`dist` needs no server of its own. A host must serve `index.html` for a folder and `404.html` for an unknown address.

| Host | For | Against |
| --- | --- | --- |
| **GitHub Pages** | No other account and no secret. The workflow is in the repository | No headers of your own. About 1 GB for a site |
| **Cloudflare Pages** | Headers of your own, a preview for each pull request | An account, and a token as a secret of the repository |
| **The server of keelgate**, behind HAProxy | No other party | The site is down when keelgate is. It needs one more container, a certificate for the name, and its own way to deploy |
