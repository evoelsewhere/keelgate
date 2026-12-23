# Register a skill marketplace

In keelgate, a tenant's users browse and read agent skills on the Skills page. The skills come from GitHub repositories that platform teams register as skill marketplaces. A marketplace can be the organisation's own repository of skills, or a third-party one such as `anthropics/skills`.

There are two ways to register one: [on the Skills page](#add-a-marketplace-in-the-console), with a GitHub integration the tenant already has, or as a declared resource with its own GitHub App, described first. Both kinds work side by side.

Each declared marketplace reads its repository with its own GitHub App. This allows a tenant to register repositories from several GitHub organisations.

The following guide assumes keelgate is already installed and the tenant exists. See [Tenants](tenants.md) to create one.

## Create the GitHub App

Create a GitHub App in the organisation that owns the repository, and give it the **Contents: Read-only** repository permission. Install it on the repository, then generate a private key. You will need the App ID from the App's settings page, the installation ID from the installation URL, and the private key.

keelgate mints every token for the marketplace's repository alone, even when the App is installed across the whole organisation. Public repositories can also be read with an App that is not installed on them.

## Register a skill marketplace

Put the App's private key in a file:

```
/etc/keelgate/secrets/keelgate-tenant-example/skills-github-app/private-key.pem
```

[Give a resource a secret](declarative-resources.md#give-a-resource-a-secret) describes the layout and the other way to supply it.

Then declare a `SkillMarketplace` in the [declared directory](declarative-resources.md#where-the-files-live):

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: SkillMarketplace
metadata:
  name: team-skills
spec:
  origin: internal
  github:
    owner: example-org
    repo: skills
    ref: main
    app:
      appID: "4015347"
      installationID: 139299720
      privateKeySecretRef:
        name: skills-github-app
        key: private-key.pem
```

- `metadata.name`: the marketplace's slug in keelgate. The name `bundles` is reserved, and a marketplace with that name is not served.
- `origin`: whether the skills are your organisation's own (`internal`) or a third party's (`external`). The Skills page shows this as a badge on every skill.
- `github.owner` and `github.repo`: the repository holding the skills. A tenant can register a repository once.
- `github.ref`: the branch to track, or a commit SHA to pin. keelgate tracks the default branch when this is left out.
- `github.app`: the App ID, the installation ID, and the tenant's Secret and key that hold the App's private key.

Every folder with a `SKILL.md` is listed as a skill when its frontmatter has a `name` and a `description`. A skill kept under more than one skills root, such as `.agents/skills/pdf` and `.claude/skills/pdf`, is listed once, from the first folder in path order.

Apply it:

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

The skills service picks the marketplace up without a restart. A new or changed marketplace without its key gets a line with the reason, and is not served:

```
Refused SkillMarketplace example/team-skills: CredentialUnavailable: Secret "skills-github-app" key "private-key.pem" is missing, empty or not offered (label keelgate.evoelsewhere.asia/trigger-source=true).
```

The Skills page lists the marketplace and its skills. When GitHub refuses the key, the marketplace is listed and its skills do not load.

Users need the `skills:read` scope to open the Skills page. Every built-in role from `keelgate-viewer` up holds it, so no role change is needed. Only a user who holds `keelgate-finops` alone needs a tenant role with the scope. See [managing roles](policy-and-roles.md#managing-roles).

## Add a marketplace in the console

You need:

- a GitHub integration of the tenant. The marketplace reads the repository with that integration's GitHub App, so nobody handles a private key. The App must be installed on a private repository, in the organisation the integration names. It can read a public repository it is not installed on, such as `anthropics/skills`.
- the `skills:marketplaces:write` scope, and permission to read contents through the integration's connection (`connection:<name>:contents:read`). No built-in tenant role holds the write scope: platform administrators have it, and you can give it to a [tenant role](policy-and-roles.md#managing-roles).

Open **Skills**, choose **Add marketplace**, and give the slug, the origin, the GitHub owner and repository, an optional branch or commit SHA, and the integration. keelgate reads the ref before it saves, so a repository or ref the App cannot read is refused in the form. The marketplace is served at once. Another replica of the skills service picks it up within 30 seconds.

Edit and delete it on the **Marketplaces** tab. The slug cannot change. Deleting a marketplace that bundles use names those bundles and asks again.

| Request | Scope | Does |
| --- | --- | --- |
| `POST /v1/marketplaces` | `skills:marketplaces:write` | Adds a marketplace from `slug`, `origin`, `owner`, `repo`, `ref` and `integration` |
| `PATCH /v1/marketplaces/{slug}` | `skills:marketplaces:write` | Changes any of those fields but `slug` |
| `DELETE /v1/marketplaces/{slug}` | `skills:marketplaces:write` | Deletes it. When bundles use it, returns `409` `marketplace_in_use` with the bundles, unless `?confirm=true` |

`keelgate apply` never changes or deletes a console marketplace. A write to a declared marketplace returns `409` `managed_by_resource`, and a tenant with API authoring turned off gets `403` `api_authoring_disabled`. When a declared marketplace has the same slug or repository as a console one, the declared one is served and the console one is listed with the conflict until one of them is removed. A declared `SkillBundle` can name only declared marketplaces. Each write records a `skills.marketplace.created.v1`, `skills.marketplace.updated.v1` or `skills.marketplace.deleted.v1` event.

## Bundle skills

A skill bundle groups skills from any of the tenant's marketplaces under one slug. Declare one as a `SkillBundle` resource (see [Declarative resources](declarative-resources.md#bundle-skills)), or manage it through the API:

| Request | Scope | Does |
| --- | --- | --- |
| `GET /v1/bundles` | `skills:read` | Lists the tenant's bundles |
| `GET /v1/bundles/{slug}` | `skills:read` | Reads one bundle |
| `POST /v1/bundles` | `skills:bundles:write` | Creates a bundle from `slug`, `name`, `description` and `skills` |
| `PATCH /v1/bundles/{slug}` | `skills:bundles:write` | Changes `name`, `description` or the whole `skills` list |
| `DELETE /v1/bundles/{slug}` | `skills:bundles:write` | Deletes a bundle |

```bash
curl -X POST https://api.example.com/v1/bundles \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"slug": "code-review", "name": "Code review",
       "skills": [{"marketplace": "team-skills", "path": "skills/pdf"}]}'
```

The slug is a lowercase DNS label. Each skill names a marketplace of the tenant and the skill's folder. A write that names another marketplace returns `400`. A skill the marketplace does not serve is kept and left out of every read of the bundle. Each skill in a read carries its title, description, repository, ref and the commit it is served at. When a marketplace cannot be read, its skills carry no catalog fields and the response lists the marketplace under `failures`.

`keelgate-builder` and the roles above it hold `skills:bundles:write`. A bundle declared as a resource returns `409` with the code `managed_by_resource` on a change or delete. Each write records a `skills.bundle.created.v1`, `skills.bundle.updated.v1` or `skills.bundle.deleted.v1` event.

A bundle holds up to 50 skills.

### Skills in runs

Assign bundles to an agent (see [Create an agent](create-an-agent.md)). Every run of the agent starts with the skills of its bundles at the commit each marketplace serves when the run starts. A skill held by two bundles is delivered once. Claude Code, Codex and OpenCode list the skills from the first turn. The sandbox mounts the same directory read-only. Run a skill script like any other command.

A skill whose marketplace or files cannot be read when the run starts is not delivered, and the run starts with the rest. If bundle resolution fails, the run starts without skills and records `skills_unavailable`. If a file fetch fails, keelgate retries the start. A denied bundle stops the run. A skill whose name is not a plain folder name, with a file outside its folder, or whose name an earlier skill already holds, is not delivered. A run starts with up to `skills.runSkillBytes` of skill files, 8 MiB by default and no cap at `0`. Set it in `config/cmd.skills-service.yaml` of the bundle. Files are counted in bundle order and then skill order, and a skill that would pass the cap is not delivered. The skills service resolves up to `skills.runResolutions` run starts at once, 2 by default, and the rest wait their turn. A file committed with mode `100755` remains executable. `GET /api/v1/runs/{id}` returns `skills`: each bundle with its skills, and each skill with its commit, or an `error` for one not delivered: `marketplace_unavailable`, `skill_unavailable`, `too_large`, `invalid_name`, `invalid_path` or `duplicate_name`. When resolution fails, `skills` carries `"error": "skills_unavailable"` and lists the bundles with no skills.

## Limits

Platform teams can cap how much of each repository keelgate reads with `marketplace.limits` in `config/cmd.skills-service.yaml` of the bundle. Skills and files over a limit are skipped and logged. Setting a limit to `0` removes it.

| Limit | Default | Caps |
| --- | --- | --- |
| `skillsPerMarketplace` | 500 | Skills listed per marketplace |
| `filesPerSkill` | 500 | Files listed per skill |
| `bytesPerFile` | 128 KiB | The size of one file |
| `skillMdBytesPerMarketplace` | 8 MiB | Every `SKILL.md` in a marketplace together |
| `bytesPerTenant` | 512 MiB | Skill files of every marketplace of one tenant together. A new commit past it is not read, and the commit served before it stays served |
| `archiveBytes` | 256 MiB | Skill files read from one commit's tarball. Files past it are read one by one |
| `fallbackReads` | 500 | Files read one by one after a tarball past `archiveBytes`. A commit with more is not read, and the commit served before it stays served |

keelgate checks each marketplace's branch for a new commit every 10 minutes. On a new commit it reads only the files the tenant does not already hold, and caches every file of every skill. A request is served the cached commit while a check runs. When no check has succeeded for an hour past the interval, a request waits for the check. A file that several commits or marketplaces of one tenant hold is cached once for that tenant. The interval is `marketplace.checkIntervalSecs` (600) in the same file. Run `docker compose up -d --force-recreate` after a change to it.

## Reference

See [Agent Skills](../adr/2026-08-17-agent-skills.md) for how keelgate reads and caches marketplaces, and [Console skill marketplaces](../adr/2026-12-23-console-skill-marketplaces.md) for those added in the console.
