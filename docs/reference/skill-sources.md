# Skill sources API

Routes of skills-service that import, upload, update and remove skills. The [skill import ADR](../adr/2026-12-23-skill-import-and-upload.md) holds the decisions, and [add skills](../guides/add-skills.md) the steps. Imported plugins have routes of their own, see the [plugins API](plugins.md).

All routes are under `/v1`. The tenant comes from the platform token.

| Route | Scope | Does |
| --- | --- | --- |
| `GET /skill-sources`, `GET /skill-sources/{slug}` | `skills:read` | Lists sources. Sources declared in files are read-only |
| `GET /skill-sources/{slug}/archive/{path...}` | `skills:read` | Downloads a skill as a ZIP file |
| `POST /skill-drafts` | `skills:write` | Starts a preview from a repository address |
| `POST /skill-uploads` | `skills:write` | Starts a preview from files |
| `GET /skill-drafts/{id}`, `GET /skill-drafts/{id}/plugins/{name}` | `skills:write` | Reads a preview |
| `GET /skill-drafts/{id}/plugins/{name}/file` | `skills:write` | Reads one file of a previewed skill |
| `POST /skill-drafts/{id}/accept` | `skills:write` | Imports the choice, or accepts an update |
| `POST /skill-sources/{slug}/check` | `skills:write` | Looks for an update and starts its preview |
| `PUT /skill-sources/{slug}`, `DELETE /skill-sources/{slug}` | `skills:write` | Changes or removes a source |
| `DELETE /skill-sources/uploads/skills/{name}` | `skills:write` | Removes an uploaded skill, with its plugin when it has one |
| `DELETE /skill-sources/uploads/plugins/{name}` | `skills:write` | Removes an uploaded plugin |

A preview lives for one hour, and only the person who started it can read or accept it. A person holds at most five previews; a new one drops the oldest. A tenant with `apiAuthoring: Disabled` gets `403` with the code `api_authoring_disabled` on every route that needs `skills:write`, except the three `GET /skill-drafts` routes.

A preview, a source and a skill of `GET /marketplaces/{slug}/skills/{path...}` carry `githubWebUrl`, the web address their `repository` is below. It is `github.webBaseURL` of skills-service, so it is the GitHub Enterprise Server address where one is set.

A stored source is also a marketplace of `GET /marketplaces`, `GET /marketplaces/skills` and the skill bundles, under its slug. Its `commit` there, and in a run, is a hash over its stored skills, not a Git commit.

## Start a preview

`POST /skill-drafts`

```json
{"address": "anthropics/claude-plugins-official", "catalog": "", "integration": ""}
```

`address` is `owner/repo`, `owner/repo@ref`, or a link on the host of `github.webBaseURL`, such as `https://github.com/`, to a repository, branch, tag, commit or folder. `catalog` picks one of several catalogs. `integration` names the connected GitHub integration of a private repository.

`201` with the preview:

```json
{
  "id": "5f0c…",
  "expiresAt": "2026-12-23T13:00:00Z",
  "kind": "marketplace",
  "update": false,
  "githubWebUrl": "https://github.com",
  "source": {"slug": "claude-plugins-official", "name": "claude-plugins-official", "exists": false, "origin": "external",
    "repository": "anthropics/claude-plugins-official", "ref": "", "folder": "", "commit": "0123…", "integration": ""},
  "catalog": ".claude-plugin/marketplace.json",
  "catalogs": [{"path": ".claude-plugin/marketplace.json", "format": "claude", "plugins": 316}],
  "plugins": [
    {"name": "example", "description": "…", "plugin": true, "repository": "anthropics/claude-plugins-official", "ref": "", "commit": "0123…",
     "read": false, "skills": [], "leftOut": [], "warnings": []},
    {"name": "by-command", "description": "", "plugin": true, "reason": "sources of kind \"command\" are not supported",
     "read": false, "skills": [], "leftOut": [], "warnings": []}
  ]
}
```

`kind` is `marketplace`, `repository` or `upload`. `source.exists` means the accept adds to or updates a stored source. A source without plugins, and an upload of loose skills, has one entry with `plugin: false`, which is already read.

## Read a plugin

`GET /skill-drafts/{id}/plugins/{name}` reads the plugin on first use and records the commit. A plugin must be read before it can be accepted.

```json
{
  "name": "docs", "description": "Documents", "plugin": true, "repository": "acme/market", "ref": "", "commit": "0123…", "read": true,
  "skills": [{
    "path": "plugins/docs/skills/pdf", "name": "pdf", "title": "PDF", "description": "…", "version": null,
    "tags": [], "tools": [], "manualOnly": false,
    "files": [{"path": "SKILL.md", "size": 812}, {"path": "run.sh", "size": 40, "executable": true}],
    "scripts": ["run.sh"],
    "omitted": [{"path": "model.bin", "reason": "over the size limit of a file"}],
    "warnings": ["SKILL.md refers to the plugin's root folder"],
    "status": "changed",
    "changes": [{"path": "SKILL.md", "status": "changed", "before": "old content", "after": "new content"}]
  }],
  "components": [], "files": [], "changes": [], "omitted": [], "options": [],
  "leftOut": [{"kind": "lspServers", "names": [".lsp.json"]}],
  "warnings": []
}
```

A plugin has the fields of a [plugin](plugins.md#a-plugin), with its `components` and the `digest` of each program. `changes` are its files outside the skills that differ from the stored version. `leftOut` names the parts that no harness uses.

`problem` is set on a skill that cannot be imported. `status` is `new`, `changed`, `unchanged` or `removed`. A change's `status` is `added`, `changed` or `removed`. `before` and `after` come only from this route, and only for text. A file that is not text has `binary: true`, and one whose executable bit alone changed `modeChanged: true`.

## Read a file of a preview

`GET /skill-drafts/{id}/plugins/{name}/file?skill={path}&file={path}` returns one file, to read before importing it, in the form of the [plugins API](plugins.md#files). `skill` is the `path` of a skill of the plugin and `file` the `path` of one of its `files`. Without `skill`, `file` is a file of the plugin.

```json
{"path": "run.sh", "content": "#!/bin/sh\n…"}
```

The content is the one stored with the preview, so it is that of the previewed commit or upload. Read the plugin first: an unread plugin lists no file. A plugin, skill or file that the preview does not list answers `404`, and a file over `bytesPerFile` answers `413`.

## Upload

`POST /skill-uploads` takes `multipart/form-data`. Send one `.zip` or `.skill` file, or the files of a folder, one part each, with the path in the folder as the part's file name, for example with `formData.append("files", file, file.webkitRelativePath)`. The field name is not read. The answer is a preview with `kind: "upload"` and the source slug `uploads`.

## Accept

`POST /skill-drafts/{id}/accept`. Send `{}` for an update preview, and for a preview with one entry to take all of it.

```json
{
  "slug": "acme-tools",
  "name": "Acme tools",
  "origin": "internal",
  "follow": false,
  "plugins": [
    {"name": "docs"},
    {"name": "pinned", "bundle": false},
    {"name": "branch", "skills": ["branch/skills/fmt"]}
  ],
  "bundle": {"slug": "review", "name": "Review"}
}
```

Every field is optional. `slug` and `name` apply to a new source. The slugs `bundles`, `drafts`, `repository`, `sources` and `uploads` are reserved; a preview proposes a free slug such as `drafts-2` instead. A plugin without `skills` is taken whole and gets a bundle that holds it, unless `bundle` is `false`. With `skills`, only those are stored, without the plugin's other parts. `programs` accepts hooks and local servers in the same step, each with the `id` and `digest` of the preview. An update preview takes `plugins` for `programs` only. `bundle` at the top makes one bundle of every chosen skill. `follow` needs `origin: "internal"`.

```json
{
  "source": {"…": "as GET /skill-sources/{slug}"},
  "bundles": [{"slug": "docs", "plugin": "docs", "skills": 1}],
  "warnings": []
}
```

## Sources

`GET /skill-sources` returns `{"sources": [summary]}`. `GET /skill-sources/{slug}` returns a summary with `plugins`, `skills` and `bundles`:

```json
{
  "slug": "acme-tools", "name": "Acme Tools", "kind": "marketplace", "origin": "external", "declared": false,
  "githubWebUrl": "https://github.com", "repository": "acme/market", "commit": "0123…", "latestCommit": "4567…", "updateAvailable": true, "follow": false,
  "checkedAt": "2026-12-23T12:00:00Z", "checkError": "", "skillCount": 3, "version": 2,
  "createdBy": {"id": "…", "name": "Alice"}, "createdAt": "…", "updatedBy": {"id": "…", "name": "Alice"}, "updatedAt": "…",
  "plugins": [{"name": "docs", "description": "", "plugin": true, "whole": true, "repository": "acme/market",
    "folder": "plugins/docs", "commit": "0123…", "latestCommit": "4567…", "leftOut": []}],
  "skills": [{"path": "plugins/docs/skills/pdf", "name": "pdf", "title": "PDF", "description": "…", "version": null,
    "plugins": ["docs"], "removed": false, "repository": "acme/market", "commit": "0123…",
    "updatedBy": {"id": "…", "name": "Alice"}, "updatedAt": "…", "files": [{"path": "SKILL.md", "size": 812}]}],
  "bundles": [{"slug": "docs", "name": "docs", "plugin": "docs", "edited": false, "skills": ["plugins/docs/skills/pdf"]}]
}
```

A declared source has `declared: true`, `skillCount: null` and empty lists but `bundles`. A skill that an update removed stays with `removed: true` while a bundle holds it. A bundle of `GET /v1/bundles` that was made from a plugin carries `"fromPlugin": {"source": "acme-tools", "plugin": "docs", "edited": false}`.

`PUT /skill-sources/{slug}` takes `version` and the fields to change: `{"version": 2, "name": "…", "origin": "internal", "ref": "main", "follow": true}`. It answers with the source.

`POST /skill-sources/{slug}/check` takes no body and answers `{"source": summary, "draft": preview}`, with `draft` `null` when the source is up to date. Both `DELETE` routes answer `204`.

## Errors

| Status | Code | When |
| --- | --- | --- |
| 400 | `invalid_request` | An address of a host other than the configured GitHub, a refused archive, a choice the preview does not hold, an integration that cannot read the repository |
| 403 | `api_authoring_disabled` | The tenant is changed in files only |
| 404 | `not_found` | No such source, preview, repository, reference or skill |
| 409 | `conflict` | A taken slug, a stale `version` or preview, a declared source |
| 409 | `in_use` | Bundles hold the skills or plugins. `details.bundles` names them |
| 413 | `too_large` | An upload or repository over a read limit |
| 502 | `marketplace_unavailable` | GitHub or the credential failed |
| 507 | `marketplace_too_large` | The tenant's skill storage budget |

## Limits

The [marketplace limits](../guides/register-skill-marketplace.md) of `marketplace.limits` hold for each source and for uploads: `skillsPerMarketplace`, `filesPerSkill`, `bytesPerFile`, `filesPerPlugin`, `bytesPerPlugin`, `skillMdBytesPerMarketplace` and `bytesPerTenant`. An upload also stops at 32 MiB received, 64 MiB unpacked, 5,000 entries or a ratio of 100 to 1. A repository archive stops at 256 MiB received, 1 GiB unpacked, 100,000 entries or 128 MiB of files that are kept. One import takes up to 20 plugins from other repositories. A bundle holds 50 skills and 20 plugins.
