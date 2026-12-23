# Create an agent

![Creating an agent in the keelgate console](https://assets.keelgate.evoelsewhere.asia/docs/guides/agent-create.gif)

In keelgate, an agent is defined by its identity, its instructions and model, the tools and systems it may reach, and the limits keelgate enforces while it runs. Each agent gets a verified identity and its own container on your tenant's network before it can touch a single tool. Open **Agents** and choose **New agent** to start the builder. The builder saves a draft as you go. Close it at any point and resume the draft from **Drafts** on the agents page.

## Identity

Give the agent a display name and a slug. The slug names the agent in scopes, URLs and its identity. It uses lowercase letters, digits and hyphens, and is at most 52 characters. The description is optional and shows in the catalogue. It also drives routing. When a [trigger lets keelgate choose](create-a-trigger.md#choose-the-agent) the agent, a decision model picks between the candidate agents by their descriptions. Describe what the agent is responsible for in a sentence or two. The trigger wizard warns when a candidate's description is under 40 characters.

The [identity model](../concepts/identity.md) you choose here is permanent.

| Model | Acts with | Started by | Scope you need |
| --- | --- | --- | --- |
| `autonomous` | Its own granted access | People, triggers and automated sources | `agents:types:autonomous:write` |
| `delegated` | The access of the person who runs it, and their budget | A person only | `agents:types:delegated:write` |

## Behaviour

Write the system instructions that describe how the agent works, then choose the framework and the model. The framework is the agent harness keelgate runs: Claude Code, Codex or OpenCode. The model list shows the models your platform team has enabled. keelgate grants the agent access to the model you pick. Changing the framework or the model later replaces the agent's containers. Runs in progress finish on the old ones, and may call the old model until they end.

### Reasoning effort

How much the model thinks is the agent's reasoning effort: `low`, `medium`, `high`, `xhigh` or `max`. Unset is the model's default, which the harness may choose itself. In an `Agent` file the field is `spec.model.reasoningEffort`. In the console the choice is under the chosen model, in the builder and under **Configure**, and offers that model's levels only. Changing to a model that does not take the chosen level sets it back to the model default and says so. A new effort applies to runs that start after the change and replaces no container. Through the API it is `reasoning_effort`, and sending an empty string on an update clears it. `GET /v1/models` lists the levels a model takes in `reasoning_efforts`, lowest first, and a model without the field takes none. keelgate checks the value against the five levels and not against the model. When a request is translated between model APIs, a level above what the model takes becomes its highest one, and a model that takes none gets no effort. A request that stays in the provider's own API reaches it unchanged.

### Model for a run

A person who starts a run can choose another model and effort for that run alone. The agent stays as it is, and its budget and guardrails apply as to any run. The agent's setting `run_model_choice` is `allowed` by default. Set it to `fixed` to run every run on the agent's own model and effort. In an `Agent` file the field is `spec.model.runChoice`. An agent whose inference scopes were named by hand in `grant_scopes` counts as `fixed`.

Through the API, `POST /api/v1/runs` takes `model_id` and `reasoning_effort`:

- Only a person, signed in or with a token of theirs, may set them. A trigger, another agent and the MCP server of the platform start runs on the agent's model.
- The person needs `inference:invoke` and `inference:<family>:<name>:use` for the chosen model.
- A `model_id` equal to the agent's model is no choice. An effort without a model applies to the agent's model. A model without an effort runs on the model's default, not on the agent's effort.

The agent's grant holds the chosen model while the run is open, so other sessions of the agent can call it during that time. The run records `model_id`, `reasoning_effort` and, when its starter chose either, `model_chosen`.

### Tags in a message

A message to an agent can tag what the task is about. `POST /api/v1/runs` and `POST /api/v1/runs/{id}/messages` take `mentions`, at most 20, each a `kind`, an `id` and the `label` that the text holds after `@`. `GET /api/v1/agent-types/{id}/mentionables?q=&kind=&run=` lists what can be tagged, at most 8 items a group, and needs the permission to start runs of the agent.

| Kind | `id` |
| --- | --- |
| `skill` | `<marketplace>/<path>` of a skill in the agent's bundles |
| `command` | `<source>/<plugin>/<name>` of a command of a plugin in the agent's bundles |
| `subagent` | `<source>/<plugin>/<name>` of a subagent of such a plugin |
| `tool` | `connection:<name>` or `mcp:<server>` |
| `repository` | `github:github.com/<owner>/<name>`, or a pasted `https` address |
| `object` | the object's key, such as `github:github.com/<owner>/<name>#12`, or a pasted address of an issue or pull request |
| `run` | the run id |
| `agent` | the agent type id |
| `file` | `workspace:<path>`, a file in the workspace of a running run |

A tag grants nothing. The platform checks each one against what the agent and the person may already use, and a tag that does not resolve refuses the whole message with its kind, label and reason. Only a person may send tags. The agent reads a block after the message that says what each tag is, and the text of a tagged run is marked there as data. Repositories are listed for GitHub connections. A GitLab repository, issue or merge request is tagged by its pasted address. For a command the agent reads its file in the run and takes the rest of the message as its arguments. For a subagent it gives that part of the work to the subagent. Uploading files is not supported yet.

### Idle timeout

A run's session closes after it has been idle for a while. A run a person or another agent starts takes the install's `agents.idleTimeout.manualSecs` (1200 seconds by default). Set `idleTimeoutSecs` on an agent (1 to 86400 seconds) to give its runs their own timeout, for example 300 seconds on a sub-agent that a parent run starts, so its sandbox is freed sooner. In an `Agent` file the field is `spec.idleTimeoutSecs`. In the console it is **Idle timeout** under **Guardrails**. Through the API it is `idle_timeout_secs`, and sending `0` on an update clears it. The timeout does not apply to a run a trigger starts: that run takes the trigger's `idleTimeoutSecs`, else the install's `agents.idleTimeout.triggerSecs`. A message from a person moves a trigger run to the agent's timeout. A message from another agent leaves a run's timeout unchanged.

## Tools and access

The agent can only reach what you grant here. Every request is checked against these grants before it runs.

- **MCP servers:** grant a whole server or individual tools. Each tool you grant becomes a scope such as `mcp:github-example-org:create_issue:use`.
- **Connections:** grant the actions the agent may take on each connected system. For systems such as GitHub, you can narrow the grant to selected repositories. The agent never sees the connection's credential.
- **Network egress:** choose `None` for platform services only, `Allowlist` for the hosts you list, or `Open` for any host. Credentialed systems are still reached only through connections. A host may be on your own network: an agent with `Open` can reach every address there that the keelgate host can reach, apart from keelgate's own networks and the host's loopback and link-local addresses. Use `Allowlist` where that matters, and close the rest with a firewall on the host.
- **Environments:** attach the [environments](../concepts/sandboxes.md) the agent may run its sandboxes in. The first one becomes the default. An agent with none runs on the `keelgate-base` image at the default size.
- **Skill bundles:** assign up to 50 [skill bundles](register-skill-marketplace.md#bundle-skills) by slug. Through the API the field is `bundles`. A bundle can hold [plugins](use-plugins.md) too. Assigning a bundle requires `skills:bundle:<slug>:use` or the covering `skills:bundle:use` scope. A missing use scope returns `403`. A create or update that adds a slug the tenant has no bundle for returns `400`, and `503` when the bundles cannot be read. On an update, leaving `bundles` out keeps the assignment and an empty list clears it. A deleted bundle's slug stays on the agent and is left out of reads, and an update may send it back. `GET /api/v1/agent-types?bundle=<slug>` lists the agents assigned a bundle.
- **Use what the repository brings:** on by default. A run then reads what its GitHub repositories hold, at most 3 of them, known before the start from its sources and the tags of its first message. It reads them only with the access the agent already has, and only public ones without a connector that reads contents. Through the API the field is `repository_content`, and `null` takes the tenant's default, which `GET` and `PUT /api/v1/agent-defaults` read and write. In an `Agent` file the field is `spec.repositoryContent`.

The effective access panel shows what the agent can reach once its environments' hosts and connections are added to its own.

## Guardrails

Every guardrail is optional. Switch on the ones you want keelgate to enforce.

| Guardrail | What it limits |
| --- | --- |
| Agent budget | Total spend per week or month |
| Run budget | Spend on a single run |
| Capacity | Concurrent runs of the agent across all its containers. The service default is 20. |
| Repeated calls | The same tool call with the same result in a row. keelgate warns after 4 and pauses the run after 8 unless you set your own. |
| Wait loops | Waits that make no progress. keelgate warns after 6 and pauses after 12 unless you set your own. |

## Review and create

Review the configuration and choose **Create agent**. keelgate checks that you hold every scope the agent would hold, then creates the agent. It shows as provisioning while keelgate sets up its identity and access, then becomes active and ready to run.

You can also create an agent through the API with `POST /api/v1/agent-types`, or with the `agents_create` tool in the keelgate MCP server. To keep agents in files, declare an `Agent`. See [Declarative resources](declarative-resources.md#create-an-agent).
