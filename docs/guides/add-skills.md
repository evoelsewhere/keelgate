# Add skills from a marketplace, a repository or a file

Skills and plugins can be added without a file on the server: imported from GitHub, or uploaded. You need the `skills:write` scope, which `platform-admin` holds. What a plugin holds beside skills, and what to do with it, is in [use plugins](use-plugins.md). The routes and their bodies are in the [skill sources API](../reference/skill-sources.md). To have a marketplace follow its repository from a file instead, see [register a skill marketplace](register-skill-marketplace.md).

A skill is text that instructs an agent, and scripts the agent may run. keelgate reads the files and never runs them. Read the preview of a repository outside your organization before you accept it.

## Import

1.  Open **Catalogs > Add to catalogs**. The button shows when you hold `skills:write` and the tenant is not changed in files only.
2.  Choose a well-known marketplace of Claude Code, Codex, Cursor or Copilot, or enter a repository: `owner/repo`, `owner/repo@ref` or a link to a folder. A repository with `SKILL.md` files and no marketplace works too.
3.  The preview opens. Nothing is saved yet. Open a plugin to see its skills, commands, agents, hooks, servers and files, what each harness uses, and warnings. Choose whole plugins or single skills: single skills come without the other parts. Select a file to read it before you import it. **Read the files on GitHub** shows the repository at the previewed commit.
4.  Select **Import**. Name the source, say whether your organization writes it, and decide about bundles. A plugin taken whole gets a bundle that holds it, unless you clear **Make a bundle of this plugin**. Hooks and local servers stay off until you accept them.
5.  The source's page names the bundles that were made. Assign a bundle on an agent's page, under **Skills and plugins**.

A preview is kept for one hour. An expired one offers **Start again**.

The same steps as an API call start like this:

```bash
curl -X POST https://api.example.com/v1/skill-drafts \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"address": "anthropics/skills"}'
```

Runs get the accepted files, also while GitHub cannot be reached or after the repository was deleted.

## Private repositories

Choose a connected GitHub integration of your tenant under **Read with**, or name it in `integration` in the API. Its account must own the repository and its App installation must include it. keelgate mints a token for that repository alone with `contents: read`. Plugins that a catalog takes from other repositories are read without a token.

An integration declared in files works, and so does one connected in the console. skills-service opens its sealed private key with `KEELGATE_SECRETS_ENCRYPTION_KEY`, which the Compose bundle passes to it.

## GitHub Enterprise Server

Set `github.webBaseURL`, `github.archiveBaseURL` and `github.apiBaseURL` in `config/cmd.skills-service.yaml`, and `github.allowPrivateAddresses: true` for a server on a private network. The compose bundle's `skills-service` already has access to the outside network.

## Upload

In **Catalogs > Add to catalogs**, drop a folder, a `.zip` or a `.skill` file, or choose one. It can hold one skill, several skills or a plugin, up to 32 MiB. The preview shows each skill, what is wrong with it, and for a name that was uploaded before, which lines change. Every type of file is kept. A folder from a browser has no file modes, so a file that starts with `#!` becomes executable. You can make one bundle of the skills in the same step.

Uploaded skills belong to the source `uploads`, and their paths are their names. Its page has **Upload**, and for each skill **Download** and **Remove**. Removing a skill that came with an uploaded plugin removes the plugin.

## Sources and updates

**Catalogs > Sources** lists where skills and plugins come from. A source's page shows its version, its plugins, who accepted each skill, and its bundles.

keelgate checks each imported source every six hours. A newer commit shows as **Update available** and changes nothing until someone accepts it. **Review update**, or **Check for updates**, opens what is added, changed and removed, with the changed lines of each file, and the hooks and servers that will need acceptance again. Select **Accept update** or **Leave it**.

**Edit** changes the name, who writes the skills, and the branch or tag. A source of your organization can follow its branch without asking.

Accepting an update changes the plugin in every bundle that holds it. A bundle from before plugins were whole follows the skills of its plugin, unless someone has edited it.

Sources declared in files show as **Managed in files** and are read-only here.

## Remove

Remove a source, or one uploaded skill, from its page. While a bundle holds one of its skills or plugins, the console names the bundles and their agents and does not remove it.
