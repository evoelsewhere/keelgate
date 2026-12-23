# Event types

Every platform event has a type of the form `<domain>.<entity>.<event>.v<N>`. The `<domain>.<entity>` prefix is the category, which the **Events** page groups into tabs and the API filters with `category`. See [events](../concepts/events.md) for the concepts and [event spine](../architecture/event-spine.md) for delivery.

The catalog lists every type below. `GET /v1/events/types` returns the same list, and `GET /v1/events/types/{type}` returns a type's JSON Schema with the field descriptions and the values each field can take. The `events.types` tool in the keelgate MCP server returns both.

## Envelope attributes

Every event carries these attributes, whatever its type.

| Attribute | Always present | Meaning |
| --- | --- | --- |
| `specversion` | Yes | The CloudEvents version, `1.0` |
| `id` | Yes | The event id |
| `source` | Yes | The binary that recorded the event |
| `type` | Yes | The event type |
| `dataschema` | No | The URL of the type's schema |
| `subject` | Yes | The resource the event is about |
| `time` | Yes | When the event was recorded |
| `datacontenttype` | Yes | `application/json` |
| `keelgatetenant` | Yes | The tenant the event belongs to |
| `keelgateprincipal` | Yes | The principal that caused the event |
| `keelgateprincipaltype` | Yes | `USER`, `AGENT`, `TRIGGER` or `SYSTEM` |
| `keelgateprincipalname` | Yes | The principal's display name |
| `keelgatedelegator` | No | The person an agent acted for |
| `keelgaterun` | No | The run the event concerns |
| `keelgateactingrun` | No | The run an agent acted from when it caused the event |
| `keelgateagent` | No | The slug of the agent the event concerns |
| `keelgatecausedby` | No | The event that led to this one |
| `keelgatechaindepth` | Yes | How many trigger-caused steps led to the event |
| `keelgatetriggers` | No | The triggers that started or messaged the run |
| `traceparent` | No | The W3C trace the event belongs to |
| `data` | Yes | The payload: `entity`, `changed`, `entity_version` and `occurred_at` |

`PAT` and human tokens record the principal type `USER`. A service token records `TRIGGER` when its subject is a trigger or trigger source, and `SYSTEM` otherwise.

## Types

### Runs

Category `agents.run`.

| Type | Recorded when |
| --- | --- |
| `agents.run.created.v1` | A run was created and queued. |
| `agents.run.placed.v1` | A run was placed on an agent container. |
| `agents.run.started.v1` | A run began executing. |
| `agents.run.resumed.v1` | An idle run began a new turn. |
| `agents.run.completed.v1` | A run finished, including a run that ended after its idle timeout. |
| `agents.run.failed.v1` | A run failed. |
| `agents.run.budget_exhausted.v1` | A budget ran out and stopped a run. |
| `agents.run.terminated.v1` | A person or the platform terminated a run. |
| `agents.run.idle.v1` | A run finished its turn and is waiting for input. |
| `agents.run.interrupted.v1` | A person stopped the run's turn. |
| `agents.run.errored.v1` | A turn ended in an error and the run continued. |
| `agents.run.guardrail_warned.v1` | The loop guard warned the agent. |
| `agents.run.guardrail_paused.v1` | The loop guard paused the run. |
| `agents.run.message_received.v1` | A person or a trigger sent the run a message. |
| `agents.run.summarized.v1` | A run's task summary was set. |
| `agents.run.linked.v1` | A run joined a link chain or gained outside objects. |

### Sandboxes

Category `agents.sandbox`.

| Type | Recorded when |
| --- | --- |
| `agents.sandbox.created.v1` | A sandbox was provisioned for a run. |
| `agents.sandbox.replaced.v1` | A run's sandbox was replaced with a different environment or image. |
| `agents.sandbox.ready.v1` | A sandbox finished provisioning. |
| `agents.sandbox.failed.v1` | A sandbox failed to provision. |
| `agents.sandbox.deleted.v1` | A run's sandbox was removed. |

### Agents

Category `agents.agent`.

| Type | Recorded when |
| --- | --- |
| `agents.agent.created.v1` | An agent was created. |
| `agents.agent.updated.v1` | An agent was changed. |
| `agents.agent.deleted.v1` | An agent was deleted. |

### Agent defaults

Category `agents.defaults`.

| Type | Recorded when |
| --- | --- |
| `agents.defaults.updated.v1` | The settings the tenant's agents take by default were saved. |

### Environments

Category `agents.environment`.

| Type | Recorded when |
| --- | --- |
| `agents.environment.created.v1` | An environment was created. |
| `agents.environment.updated.v1` | An environment was changed. |
| `agents.environment.deleted.v1` | An environment was deleted. |
| `agents.environment.setup_cleared.v1` | What an environment's setup script kept was cleared. |

### Graders

Category `agents.grader`.

| Type | Recorded when |
| --- | --- |
| `agents.grader.created.v1` | A Grader was created. |
| `agents.grader.updated.v1` | A Grader was changed. |
| `agents.grader.deleted.v1` | A Grader was deleted. |

### Sandbox images

Category `platform.sandbox_image`.

These events record the sandbox images added in the console. The payload never has a credential. Replaced registry credentials are an update whose changed field is `credential_updated_at`. An image declared in a file records none of these.

| Type | Recorded when |
| --- | --- |
| `platform.sandbox_image.created.v1` | A sandbox image was added in the console. |
| `platform.sandbox_image.updated.v1` | A sandbox image or its registry credentials were changed in the console. |
| `platform.sandbox_image.deleted.v1` | A sandbox image was deleted in the console. |

### Services of a team's own

Category `platform.sandbox_service`.

These events record the services added in the console. The payload has no credential and no variable.

| Type | Recorded when |
| --- | --- |
| `platform.sandbox_service.created.v1` | A service of the team was added in the console. |
| `platform.sandbox_service.updated.v1` | A service of the team or its registry credentials were changed in the console. |
| `platform.sandbox_service.deleted.v1` | A service of the team was deleted in the console. |

### Trigger deliveries

Category `triggers.delivery`.

| Type | Recorded when |
| --- | --- |
| `triggers.delivery.failed.v1` | A fire could not start its run. |
| `triggers.delivery.denied.v1` | A fire was refused for lack of permission. |

### Triggers

Category `triggers.trigger`.

| Type | Recorded when |
| --- | --- |
| `triggers.trigger.autopaused.v1` | A trigger paused itself after repeated failures. |
| `triggers.trigger.created.v1` | A trigger was created. |
| `triggers.trigger.updated.v1` | A trigger was changed. |
| `triggers.trigger.deleted.v1` | A trigger was deleted. |

### Trigger sources

Category `triggers.source`.

| Type | Recorded when |
| --- | --- |
| `triggers.source.created.v1` | A webhook source was created. |
| `triggers.source.updated.v1` | A webhook source was changed. |
| `triggers.source.deleted.v1` | A webhook source was deleted. |

### Integration feedback

Category `triggers.feedback`.

| Type | Recorded when |
| --- | --- |
| `triggers.feedback.write.v1` | The state of a delivery's runs failed to write to the item the delivery came from. The payload's `status` is the provider's HTTP status for a refused or unavailable write, and is omitted when the provider gave no response, as for a mint failure or a network error. |

### Budgets

Category `inference.budget`.

| Type | Recorded when |
| --- | --- |
| `inference.budget.threshold_crossed.v1` | Spend against a budget passed 50%, 80% or 100% of its limit. |
| `inference.budget.exceeded.v1` | An exhausted budget refused a request. |

### Model providers

Category `inference.provider`.

Providers serve every tenant, so these events are recorded in the tenant of the person who made the change. The payload never carries the API key. A new key shows as a change of `credential_updated_at`. A provider declared in a file records none of these.

| Type | Recorded when |
| --- | --- |
| `inference.provider.created.v1` | A model provider was added in the console. |
| `inference.provider.updated.v1` | A model provider or its API key was changed in the console. |
| `inference.provider.deleted.v1` | A model provider was deleted in the console. |

### Integrations

Category `agents.integration`.

These events record the integrations that are connected in the console. The payload has the name, the provider and the display name, and never a credential. A replaced private key, token, webhook secret or client secret is an update whose changed field is `credential_updated_at`. An integration declared in a file records none of these.

| Type | Recorded when |
| --- | --- |
| `agents.integration.created.v1` | An integration was connected in the console. |
| `agents.integration.updated.v1` | An integration or one of its credentials was changed in the console. |
| `agents.integration.deleted.v1` | An integration was disconnected in the console. |

### Connections

Category `agents.connection`.

These events record the connections that are added in the console. The payload has the name, the kind and the host, and never the credential. A replaced credential is an update whose changed fields include `credential_updated_at`. A connection declared in a file records none of these.

| Type | Recorded when |
| --- | --- |
| `agents.connection.created.v1` | A connection was added in the console. |
| `agents.connection.updated.v1` | A connection or its credential was changed in the console. |
| `agents.connection.deleted.v1` | A connection was deleted in the console. |

### MCP servers

Category `agents.mcp_server`.

These events record the MCP servers that are added in the console. The payload has the name, the display name and the address, and no header. A replaced credential header is an update whose changed fields include `credential_updated_at`. A server declared in a file records none of these.

| Type | Recorded when |
| --- | --- |
| `agents.mcp_server.created.v1` | An MCP server was added in the console. |
| `agents.mcp_server.updated.v1` | An MCP server or its credentials were changed in the console. |
| `agents.mcp_server.deleted.v1` | An MCP server was deleted in the console. |

### OAuth clients

Category `agents.oauth_client`.

These events record the OAuth clients that are added in the console. A client has no secret. A client declared in a file records none of these.

| Type | Recorded when |
| --- | --- |
| `agents.oauth_client.created.v1` | An OAuth client was added in the console. |
| `agents.oauth_client.updated.v1` | An OAuth client was changed in the console. |
| `agents.oauth_client.deleted.v1` | An OAuth client was deleted in the console. |

### Sessions

Category `identity.session`.

| Type | Recorded when |
| --- | --- |
| `identity.session.created.v1` | A person signed in. |

### Personal access tokens

Category `identity.pat`.

| Type | Recorded when |
| --- | --- |
| `identity.pat.created.v1` | A personal access token was issued. |
| `identity.pat.revoked.v1` | A personal access token was revoked. |
| `identity.pat.updated.v1` | A personal access token's scopes changed. |

### Delegations

Category `identity.delegation`.

| Type | Recorded when |
| --- | --- |
| `identity.delegation.issued.v1` | A person delegated to an agent. |

### Tenant switches

Category `identity.tenant`.

| Type | Recorded when |
| --- | --- |
| `identity.tenant.switched.v1` | A person switched tenant. |

### Integration account links

Category `identity.integration_link`.

| Type | Recorded when |
| --- | --- |
| `identity.integration_link.created.v1` | An outside account was linked to a person. |
| `identity.integration_link.removed.v1` | An outside account was unlinked from a person. |

### Grants

Category `policy.grant`.

| Type | Recorded when |
| --- | --- |
| `policy.grant.created.v1` | A grant was created. |
| `policy.grant.updated.v1` | A grant was changed. |
| `policy.grant.deleted.v1` | A grant was deleted. |

### Roles

Category `policy.role`.

| Type | Recorded when |
| --- | --- |
| `policy.role.created.v1` | A role was created. |
| `policy.role.updated.v1` | A role was changed. |
| `policy.role.deleted.v1` | A role was deleted. |

### Tenant budget

Category `policy.tenant_budget`.

| Type | Recorded when |
| --- | --- |
| `policy.tenant_budget.created.v1` | The tenant budget was set. |
| `policy.tenant_budget.updated.v1` | The tenant budget was changed. |
| `policy.tenant_budget.deleted.v1` | The tenant budget was removed. |

### Skill bundles

Category `skills.bundle`.

| Type | Recorded when |
| --- | --- |
| `skills.bundle.created.v1` | A bundle of skills and plugins was created. |
| `skills.bundle.updated.v1` | A bundle of skills and plugins was changed. |
| `skills.bundle.deleted.v1` | A bundle of skills and plugins was deleted. |

### Skill plugins

Category `skills.plugin`. The payload names the plugin and what changed: the hooks and local servers whose acceptance changed, each with its digest, the keys of options, and the remote servers connected. It never holds an option value.

| Type | Recorded when |
| --- | --- |
| `skills.plugin.updated.v1` | A program of a plugin was accepted or taken back, an option was set, or a server was connected. |

### Skill sources

Category `skills.source`. The payload names the source, its commits, its skills and its plugins, and never holds their content.

| Type | Recorded when |
| --- | --- |
| `skills.source.created.v1` | Skills or plugins were imported or uploaded as a new source. |
| `skills.source.updated.v1` | A source of skills and plugins was changed, or a version of it was accepted. |
| `skills.source.update_available.v1` | A source of skills and plugins has a newer version that nobody has accepted. |
| `skills.source.deleted.v1` | A source of skills and plugins was removed. |

### Platform settings

Category `platform.setting`.

A change of a setting of the install, recorded in the tenant of the person who made it. The payload has the key and the value before and after it, a default included. A theme is in it as its SHA-256 only.

| Type | Recorded when |
| --- | --- |
| `platform.setting.updated.v1` | A setting of the install was changed in the console. |
| `platform.setting.reset.v1` | A setting of the install went back to its default. |

### Theme files

Category `platform.theme_asset`. The payload has the name, type and size of the file and never the file.

| Type | Recorded when |
| --- | --- |
| `platform.theme_asset.uploaded.v1` | A logo, favicon or font was uploaded for the theme in the console. |

### Declared resources

Category `declarative.resource`.

| Type | Recorded when |
| --- | --- |
| `declarative.resource.failed.v1` | A declared resource could not be applied. |
