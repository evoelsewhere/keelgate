# Plugins API

Routes of skills-service for imported plugins. The [catalogs ADR](../adr/2026-12-23-catalogs-skills-and-plugins.md) holds the decisions, and [use plugins](../guides/use-plugins.md) the steps. Importing goes through the [skill sources API](skill-sources.md).

All routes are under `/v1`. The tenant comes from the platform token.

| Route | Scope | Does |
| --- | --- | --- |
| `GET /plugins?search=&source=` | `skills:read` | Lists plugins by name |
| `GET /plugins/{source}/{name}` | `skills:read` | Reads a plugin with its parts, files, options and bundles |
| `GET /plugins/{source}/{name}/file?path=` | `skills:read` | Reads one file |
| `PUT /plugins/{source}/{name}/programs` | `skills:write` | Accepts hooks and local servers, or takes them back |
| `PUT /plugins/{source}/{name}/options` | `skills:write` | Sets option values |
| `PUT /plugins/{source}/{name}/servers/{server}` | `skills:write` | Records the MCP server a remote server was connected as |
| `DELETE /plugins/{source}/{name}/servers/{server}` | `skills:write` | Forgets that |
| `DELETE /skill-sources/uploads/plugins/{name}` | `skills:write` | Removes an uploaded plugin |

`{source}` is the slug of the source. A tenant with `apiAuthoring: Disabled` gets `403` on the routes that need `skills:write`.

## A plugin

`GET /plugins` answers `{"plugins": [summary]}`. A summary:

```json
{
  "source": "official", "sourceName": "claude-plugins-official", "name": "code-review", "title": "Code Review", "description": "…",
  "version": "1.2.0", "format": "claude", "repository": "anthropics/claude-plugins-official", "folder": "plugins/code-review",
  "commit": "0123…", "updateAvailable": false, "counts": {"skill": 2, "command": 1, "hook": 3},
  "programs": {"total": 3, "accepted": 0}, "servers": {"total": 1, "connected": 0, "changed": 0},
  "bundles": [{"slug": "code-review", "name": "Code review"}]
}
```

`GET /plugins/{source}/{name}` adds `author`, `license`, `homepage`, `keywords`, `manifestPath`, `manifest`, `readme`, `skills`, `skillUses`, `components`, `files`, `omitted`, `options`, `dependencies`, `network`, `warnings`, `complete`, `updatedBy` and `updatedAt`. `complete: false` is a plugin whose other parts are unknown, because it was imported before they were read or because only single skills were chosen. Import it again to get them.

## Components

```json
{
  "id": "hook:PreToolUse-1", "kind": "hook", "name": "PreToolUse-1", "file": "hooks/hooks.json",
  "hook": {"event": "PreToolUse", "matcher": "Bash", "type": "command", "command": "sh \"${CLAUDE_PLUGIN_ROOT}/hooks/guard.sh\"", "timeoutSecs": 30, "format": "claude"},
  "uses": [
    {"harness": "claude-code", "state": "accept"},
    {"harness": "codex", "state": "no", "note": "Codex does not run hooks from plugins here."},
    {"harness": "opencode", "state": "no", "note": "OpenCode does not run hooks from plugins here."}
  ],
  "acceptance": {"digest": "9f86…", "accepted": false}
}
```

`kind` is `command`, `agent`, `rule`, `hook`, `mcp_server`, `lsp_server`, `output_style`, `workflow`, `monitor`, `theme`, `channel`, `eval`, `bin`, `mod`, `app`, `extension` or `other`. `problem` says why a part cannot be used at all, and `blocked` which option it waits for.

`state` is `yes`, `accept` (after someone accepted it), `gateway` (as an MCP server of the tool gateway) or `no`.

A header or an environment variable that holds a credential has `credential: true` and no value. Its value in the plugin's file is not copied.

`file` is the file a part is delivered from. For an agent that Codex keeps in TOML it is a Markdown file made on import, and `sourceFile` is the author's file. Only the name, the description and the instructions reach an agent.

## Accept programs

```json
{"accept": [{"id": "hook:PreToolUse-1", "digest": "9f86…"}], "revoke": ["mcp_server:local"]}
```

`digest` is the one the plugin was read with. It covers the definition, the plugin's option values, which every program has in its environment, and every file of the plugin. Another digest answers `409`: read the plugin again. An acceptance ends when the digest changes, and then `acceptance.outdated` is `true`. It does not come back when the change is undone.

## Set options

```json
{"values": {"SITE": "https://acme.example", "LIMIT": 20, "REGION": null}}
```

`null` clears a value. A wrong value answers `400` with a reason for each field in `details.fields`. An option with `sensitive: true` is refused: its place is the credential of an MCP server.

## Connect a server

A component with a remote server has `connection`:

```json
{"state": "changed", "server": "linear", "digest": "77ab…", "reason": "The address or the headers changed. Review them and connect again.",
  "connectedBy": {"id": "…", "name": "Alice"}, "connectedAt": "…", "previous": {"url": "https://old.example/mcp", "headers": []}}
```

`state` is `not_connected`, `connected`, `changed` or `impossible`. `filled` holds the address and the headers with the option values in place. First create the MCP server, then record it with `{"server": "linear", "digest": "77ab…"}`. skills-service does not know whether that MCP server still exists.

## Files

A file answers with its text, or with an image in base64:

```json
{"path": "assets/logo.png", "content": "iVBORw0…", "encoding": "base64", "mediaType": "image/png", "type": "image", "size": 812}
```

`type` is `text`, `image` or `binary`. A binary file, a text over 1 MiB and an image over 2 MiB have no content.

## Bundles

A bundle of `GET /bundles` lists `plugins` beside `skills`, each with its skills, programs and, in `uses`, what each harness leaves out. `toAccept` counts, per harness, the programs it runs once someone accepts them and that nobody has, so a hook does not count for Codex or OpenCode. `servers` lists the remote servers that a harness can use, each as `{"name", "state", "server"}`: the `state` of its connection as on the plugin, and the MCP server it was connected as. `POST /bundles` takes `"plugins": [{"source": "official", "name": "code-review"}]`. `PATCH /bundles/{slug}` takes `plugins` for the whole list, or `add_plugins` and `remove_plugins`.

## Errors

The codes are those of the [skill sources API](skill-sources.md#errors). Removing a source or an uploaded plugin that a bundle holds answers `409` with the code `in_use`.
