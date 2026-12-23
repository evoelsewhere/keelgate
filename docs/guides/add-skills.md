# Add skills from a marketplace, a repository or a file

Skills can be added without a file on the server: imported from GitHub, or uploaded. You need the `skills:write` scope, which `platform-admin` holds. The routes and their bodies are in the [skill sources API](../reference/skill-sources.md). To have a marketplace follow its repository from a file instead, see [register a skill marketplace](register-skill-marketplace.md).

A skill is text that instructs an agent, and scripts the agent may run. keelgate reads the files and never runs them. Read the preview of a repository outside your organization before you accept it.

## Import

1.  Start a preview with the address of the repository: `owner/repo`, `owner/repo@ref` or a link to a folder. The plugin marketplaces of Claude Code, Codex, Cursor and Copilot are read, and any repository with `SKILL.md` files.
2.  Open the plugins you want. The preview lists their skills, files and scripts, names the hooks, commands, agents and servers that are not imported, and warns about files a skill expects outside its folder.
3.  Accept. A plugin taken whole becomes a bundle that you can assign to an agent.

```bash
curl -X POST https://api.example.com/v1/skill-drafts \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"address": "anthropics/skills"}'
```

Runs get the accepted files, also while GitHub cannot be reached or after the repository was deleted.

## Private repositories

Name a GitHub integration of your tenant in `integration`. Its account must own the repository and its App installation must include it. keelgate mints a token for that repository alone with `contents: read`. Plugins that a catalog takes from other repositories are read without a token.

An integration declared in files works as it is. An integration connected in the console keeps its private key sealed, and skills-service opens it only when `KEELGATE_SECRETS_ENCRYPTION_KEY` is set in its environment. The Compose bundle does not set it for this service, because the key also opens the other sealed credentials. To allow it, add the variable to the `skills-service` environment in `compose.yaml`.

## GitHub Enterprise Server

Set `github.webBaseURL`, `github.archiveBaseURL` and `github.apiBaseURL` in `config/cmd.skills-service.yaml`, and `github.allowPrivateAddresses: true` for a server on a private network. The compose bundle's `skills-service` already has access to the outside network.

## Upload

Upload a folder, a `.zip` or a `.skill` file with one skill, several skills or a plugin. Uploaded skills belong to the source `uploads`, and their paths are their names. Uploading a name again shows the changes and replaces the skill.

## Updates

keelgate checks each imported source every six hours. A newer commit shows as an update and changes nothing until someone accepts it. The update preview shows added, changed and removed skills with the old and new content of each changed file. A source that belongs to your organization (`origin: internal`) can set `follow` to take new commits by itself.

Accepting an update changes the bundles made from its plugins, except bundles that someone has edited.

## Remove

Remove a source, or one uploaded skill, after no bundle holds its skills.
