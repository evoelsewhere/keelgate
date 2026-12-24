# Cloud Model Providers and Extra Headers in the Console

**Status:** Accepted  
**Date:** 2026-12-24  
**Deciders:** khuonghung  
**Technical Story:** [Cloud providers in the console PRD](../prd/console-cloud-providers.md). An admin adds AWS Bedrock, Google Vertex AI and Azure in the browser, and sets extra request headers.  
**Amends:** [Console Setup](2026-12-23-console-setup.md), sections 2 and 3, which know the `compatible` type only.

---

## Context

The console creates rows of `inference_providers` with a preset, and every preset is an endpoint of the `compatible` type with one API key. The gateway has connectors for Bedrock, Vertex AI and Azure, which only a declared provider can use. Their credentials differ: an AWS key pair, a Google service account key in JSON, an Azure API key.

The question touched is *How does it connect?* The answer to the other two stays: a provider belongs to the platform, and writing one needs `platform:catalog:write`.

### What a form adds that a file does not have

A file is written by the operator, who already controls the server. A form is filled in by a catalog admin, who does not. Three inputs could turn the gateway against its operator:

- **A region or location is part of a host name.** The Bedrock connector calls `bedrock-runtime.<region>.amazonaws.com`. A region of `example.com/x` would send signed requests to another host.
- **A service account key names the address that gets its token.** `token_uri` in the JSON is an address the gateway posts to.
- **An empty credential means the server's own.** The AWS and Google libraries fall back to the identity of the machine. A catalog admin would spend, and act with, the operator's cloud identity.

---

## Decision

### 1. Presets and storage

`bedrock`, `vertexai` and `azure` become presets, each of the provider type of the same name. The provider is named `<type>:<name>`, as a declared one is. The spec is the v1alpha1 spec without secret references. The sealed credential stays in `sealed_api_key`, bound to the same place, whatever its shape:

| Preset | Sealed text |
| --- | --- |
| `anthropic`, `openai`, `compatible`, `azure` | The API key |
| `bedrock` | JSON with `access_key_id` and `secret_access_key` |
| `vertexai` | The service account key, as JSON |

One migration widens the check of `preset`.

### 2. API

The routes stay. A request carries one block for its preset and one credential:

```json
{ "name": "bedrock", "preset": "bedrock", "display_name": "AWS Bedrock",
  "bedrock": { "region": "us-east-1", "assume_role_arn": "", "external_id": "" },
  "aws_key": { "access_key_id": "…", "secret_access_key": "…" } }

{ "name": "vertexai", "preset": "vertexai",
  "vertexai": { "project_id": "my-project", "location": "us-central1", "anthropic_location": "us-east5" },
  "service_account_key": "{…}" }

{ "name": "azure", "preset": "azure",
  "azure": { "endpoint": "https://my.openai.azure.com", "api_version": "2024-10-21", "anthropic_endpoint": "" },
  "api_key": "…" }
```

- `PUT /providers/{name}` takes the same block. A block that is absent stays, and one that is present replaces the stored block in full. A block of another preset is refused.
- `PUT /providers/{name}/credential` and both tests take the credential of the preset. A credential of another shape is refused.
- `headers` is a list of `name` and `value` for the `anthropic`, `openai` and `compatible` presets. Absent keeps the stored list and an empty list clears it. Headers follow the rules of a declared one: at most 20, no repeated name, none that the platform owns. A value is printable text of at most 1024 characters.
- `GET /providers` returns the block and the headers of a console provider, for the form. It returns no credential.
- `project_id` may be left out: it is then the one in the service account key.

### 3. What the form may send

- **Every preset but `compatible` needs a credential.** The gateway never falls back to the identity of the server for a console provider, also when a stored credential cannot be opened: the provider then fails with "enter it again".
- **A region matches `^[a-z]{2,4}(-[a-z]+)+-[0-9]{1,2}$`.** A location is at most 32 lower-case letters, digits and hyphens. A project follows Google's rule for project ids. All three are checked again when the connector is built.
- **A service account key** has the type `service_account`, a client email and a private key that parses. Its `token_uri` is empty or `https://oauth2.googleapis.com/token`, and its `universe_domain` is empty or `googleapis.com`. Fields the gateway does not need are dropped before sealing.
- **An Azure endpoint** is an address like that of a compatible provider: `https`, checked on the socket, no redirect to another host, no user, query or fragment. A change of either endpoint needs the key again.
- **Errors are fixed texts.** An upstream answer can quote the credential, so a test, a status and a log carry the result and the status code only. This holds for the three new types as it does for `compatible`.

### 4. Test

A test builds the connector for this request alone and lists the models, which costs nothing. It has 15 seconds. The results are the existing ones. AWS and Google answers of "not authorized" count as `key_refused`.

### 5. Idle time of a trigger

The triggers API has `idle_timeout_secs`. The console sends it, so nothing changes in the backend.

---

## Considered Options

- **A second column for each kind of credential (rejected).** Every read, scrub and test would need to know four columns. One sealed text with one place is what the store, the events and the leak test already cover.
- **The server's identity as a checkbox (rejected).** It is convenient on EC2, and it lets a catalog admin act as the machine. An operator who wants it writes three lines of YAML.
- **Secret header values (deferred).** They need sealing per header and rules for a change of address, as MCP servers have. A file covers them until someone needs them in the console.
- **Only Microsoft host names for Azure (rejected).** Companies put a gateway of their own in front of Azure. The socket check and the scrubbed errors already cover the risk.

---

## Consequences

- The event of a provider change gains the region, project, locations, endpoints and header names, never a header value. A change of a header value alone still records an update.
- The MCP tool `models.providers.update` gains the same blocks and headers, and no credential.
- A gateway of an older version does not know the new presets. Roll back by deleting those providers first: the check of the older schema would refuse their rows.
