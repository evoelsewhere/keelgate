# Use plugins

A plugin is a set of parts that belong together: skills, commands, agents, rules, hooks and MCP servers, with a manifest and a version. Import one written for Claude Code, Codex, Cursor or Copilot, and agents on Claude Code, Codex and OpenCode use the parts that their harness has a place for.

Importing works as for skills, see [add skills](add-skills.md). This guide is about what comes after. You need the `skills:write` scope to change a plugin, and `skills:read` to look at it. The routes are in the [plugins API](../reference/plugins.md). The `catalogs.*` tools of the keelgate MCP server import and update sources, read plugins, fill in options and manage bundles. Accepting programs stays with a person, in the console.

## What each harness uses

| Part | Claude Code | Codex | OpenCode |
| --- | --- | --- | --- |
| Skills | Yes, `plugin:skill` | Yes, `$plugin:skill` | Yes, by its own name |
| Commands | Yes, `/plugin:command` | Yes, `$plugin:command` | Yes, `/plugin/command` |
| Agents | Yes, `plugin:agent` | Yes, `plugin-agent`, without tool limits | Yes, `plugin-agent`, without tool limits |
| Rules | Yes, as instructions | Yes, as instructions | Yes, as instructions |
| Hooks | After you accept them, in the formats of Claude Code and Codex | No | No |
| Local MCP servers | After you accept them | After you accept them | After you accept them |
| Remote MCP servers | Through the tool gateway | Through the tool gateway | Through the tool gateway |
| Language servers, output styles, workflows, themes, monitors, ChatGPT apps, Copilot extensions | No | No | No |

The plugin's page shows this table for the plugin at hand, with a reason for each "no". A subagent of a plugin runs on the model of the run, whatever model its file names.

## Fill in the options

A plugin can ask for values, such as the address of your site. Open **Catalogs > Plugins**, choose the plugin and fill in **Options**. A part that needs an empty option stays off and says which one.

A secret option has no field there. Its place is the form of the MCP server that uses it, where it is stored sealed. A hook, a local server or a text that needs a secret stays off, because an agent can read what reaches its sandbox.

## Accept hooks and local servers

A hook and a local MCP server are programs. Nothing of them runs until someone accepts them.

1.  Open the plugin and go to **Programs**. Each one shows its command, the folder it starts in and its environment, and the file it runs opens beside it.
2.  Read them. A character that shows nothing is written out, such as `<U+202E>`.
3.  Select **Accept**. **Take back** turns it off for the next run.

An accepted program runs in the sandbox of the run. It reaches what the agent reaches: its requests pass the same proxy and the same policy, and it gets no credential. When a local server asks for a variable, as in `TOKEN: ${MY_TOKEN}`, it gets the value that the sandbox has under that name, and nothing when there is none. A hook runs only while the run has a sandbox.

A hook is not a security barrier. When it fails, takes too long or loses the sandbox, the agent goes on. Use [policy](policy-and-roles.md) to forbid something.

The acceptance is for the plugin as it is now. When an update changes any file of the plugin, or someone changes one of its options, the program stops and asks for acceptance again.

## Connect a remote MCP server

1.  On the plugin's page, under **Servers**, select **Connect**. The form for MCP servers opens with the name, the address and the header names. Every secret field is empty.
2.  Enter the credentials, test the server and save it.
3.  Grant its tools to an agent, as for any [MCP server](register-mcp-server.md). Giving an agent the plugin does not give it a tool.

A server cannot be connected when its address does not use `https`, is private or on the author's own computer, or needs an option without a value. The page says which.

When an update changes the address or the headers, your MCP server stays as you saved it. The plugin's page shows the difference and asks you to connect again.

## Give a plugin to agents

Put the plugin in a bundle and assign the bundle to an agent, under **Skills and plugins** in its settings. A bundle holds skills and plugins side by side, up to 50 skills and 20 plugins. A plugin in a bundle is whole and follows its accepted updates.

The settings say what the agent's harness will not use, and which programs wait for someone to accept them. A run's page lists the plugins it started with and what became of each part.

In a message, type `@` to tag a command or an agent of a plugin.

## What a repository brings

Many repositories hold skills, commands, agents and rules for one tool or several. An agent uses them too, when **Use what the repository brings** is on:

- A run that knows its GitHub repository before the start, from a trigger or a tag in the first message, has them in its first turn, under the name of the repository. They come from the default branch, and only when the agent can read the repository. An agent that acts for the person who starts it gets this from public repositories only.
- A repository that is cloned later is announced to the agent after the command that cloned it.

Hooks, MCP servers and settings of a repository never run or apply. The run's page names them. To use one, select **Import from this repository** and accept it in Catalogs.

Set it for one agent in its settings, or for the organization on the page of agents. When it is off, no repository is read before the start and none is announced. An agent on Claude Code then does not load the skills and the `CLAUDE.md` of a checkout either.

A skill of a repository never replaces one of the catalog: it has the name of the repository in front.

## Upload a plugin

Drop the plugin's folder or a ZIP file of it in **Add to catalogs**. An uploaded plugin belongs to the source `uploads`. Uploading it again shows what changes and replaces it.

## Limits

A file is up to 4 MiB, a plugin up to 2,000 files and 16 MiB. A run starts with up to 32 MiB of catalog files. The limits are `marketplace.limits` and `skills.runSkillBytes` in `config/cmd.skills-service.yaml`, see [limits](register-skill-marketplace.md#limits).
