# Register an inference provider

Register each model provider with an `InferenceProvider` in the [declared directory](declarative-resources.md#where-the-files-live). A provider belongs to the platform and serves every tenant. Its name is `<type>:<metadata.name>`, for example `compatible:openrouter`.

The following guide assumes keelgate is already installed. See [Deploying keelgate](deployment.md) for the install.

A platform admin can also add AWS Bedrock, Google Vertex AI, Azure, Anthropic, OpenAI and compatible providers [in the console](#add-a-provider-in-the-console), with no file. Each provider has one owner: the console shows a declared one read-only, and `keelgate apply` never changes or removes one made in the console. A name can be used once.

## Add a provider in the console

Under **Model Gateway**, **Catalog**, **Providers**, people who hold `platform:catalog:write` can add, test, edit, disable and delete a provider and replace its credential. `catalog.apiAuthoring: false` turns this off.

| Provider | Asks for | Optional |
| --- | --- | --- |
| AWS Bedrock | Region, access key id, secret access key | Role to assume, external id |
| Google Vertex AI | Location, service account key as a file or text | Project, taken from the key; location of Claude models |
| Azure | Endpoint, API key | API version, `2024-10-21` unless changed; endpoint of Claude models |
| Anthropic, OpenAI | API key | Extra headers |
| Compatible | Address, APIs | API key, extra headers, decision models |

- The credential is encrypted with `KEELGATE_SECRETS_ENCRYPTION_KEY`, can be replaced, and is never shown again.
- A change of the address, or of either Azure endpoint, needs the key again, and a test with the stored key uses the stored address.
- A cloud provider made here uses only the credential you enter. It never uses the identity of the server, also when the stored credential cannot be read: enter it again.
- Errors of a cloud provider do not repeat what AWS, Google or Azure wrote where that text could quote the credential.
- The address must be a public `https` one, without a user, a query or a fragment. A redirect to another host is refused.
- `KEELGATE_ENDPOINTS_ALLOW_PRIVATE=true` in `.env` also allows `http` and private addresses, for a model server on your network. Loopback, link-local and the addresses of keelgate's own networks stay refused. A server on the host of keelgate itself is often in one of those, so declare it in a file instead.
- An Azure endpoint must use `https`, also with `KEELGATE_ENDPOINTS_ALLOW_PRIVATE=true`. The gateway calls the addresses you enter directly, not through a proxy of the server. Bedrock and Vertex AI are called at their vendor's hosts, through the proxy when one is set.
- A provider with virtual models cannot be deleted. Remove their routes first.
- Anthropic and OpenAI providers take their vendor's list prices, and Bedrock, Vertex AI and Azure the prices of their type. A model without a price does not count against budgets.

**Extra headers** are under **More settings** of the Anthropic, OpenAI and compatible cards, as name and value. The rules are those of [a declared header](#send-extra-request-headers). Everyone who can read the catalog sees the values, so they are not for secrets.

Some settings need a file: the identity of the server itself, temporary AWS credentials with a session token, a session name and a header value from a Secret.

To install an older version of keelgate, delete the Bedrock, Vertex AI and Azure providers made in the console first. The older version does not know them, and its database migration refuses to run down while one exists.

A **Compatible** provider also asks what the endpoint serves: chat, responses, embeddings or decisions. **Test connection** finds what it can without cost: it lists the models, reads `architecture.output_modalities` and posts an empty body to each route. Where the endpoint does not mark its decision models, name them in the form. **TypeSafe** and **OpenRouter** fill in the address. See [Register a decision model](#register-a-decision-model).

After you save a provider, choose the models to offer. A provider offers nothing until a virtual model routes to it.

## Store the credentials

A provider names its credentials as Secrets of the platform. As files, the API key of the provider below is:

```
/etc/keelgate/secrets/keelgate-system/openrouter/apiKey
```

[Give a resource a secret](declarative-resources.md#give-a-resource-a-secret) describes the layout and the other way to supply it. A `Secret` document for a provider sets `metadata.namespace: keelgate-system`.

## Apply a provider

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

The gateway loads a new or changed provider at once, and a changed credential within 15 seconds. It needs no restart.

## Register OpenRouter or any compatible endpoint

The `compatible` type registers any endpoint that serves OpenAI chat completions, Responses or embeddings, or Anthropic Messages. Examples are OpenRouter, OpenAI, Anthropic and vLLM.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: InferenceProvider
metadata:
  name: openrouter
spec:
  type: compatible
  displayName: OpenRouter
  models:
    - anthropic/claude-haiku-4.5
    - openai/gpt-oss-20b
  compatible:
    baseURL: https://openrouter.ai/api/v1
    apis:
      - chatCompletions
      - responses
      - messages
    apiKeySecretRef:
      name: openrouter
      key: apiKey
```

**Fields**

- `apis`: the APIs the endpoint serves. One or more of `chatCompletions`, `responses`, `embeddings`, `messages` and `systemone`. See [Register a decision model](#register-a-decision-model).
- `baseURL`: the endpoint's API root, over `http` or `https`. For example `https://openrouter.ai/api/v1`. It must end in `/v1` when `apis` includes `messages`.
- `apiKeySecretRef`: the Secret and key that hold the API key. Omit it for an endpoint without authentication.
- `models`: the models the provider offers. Omit it to offer every model the endpoint lists. Required when the endpoint has no model list.
- `decisionModels`: model ids served on `systemone` by an endpoint that serves chat models too and does not mark its decision models. Requires `systemone` in `apis`. See [Register a decision model](#register-a-decision-model).

**APIs the endpoint does not serve**

The gateway sends a listed API to the endpoint as is. An API missing from `apis` is handled as follows:

- `chatCompletions`: sent as `messages`.
- `responses`: sent as `chatCompletions`, or as `messages` when `chatCompletions` is not listed.
- `messages`: refused.
- `embeddings`: refused.

**Common endpoints**

- Anthropic API: `baseURL` is `https://api.anthropic.com/v1`. `apis` is `messages`.
- OpenAI API: `baseURL` is `https://api.openai.com/v1`. `apis` is `chatCompletions`, `responses` and `embeddings`.

## Send extra request headers

Some endpoints need more than the API key, such as an `anthropic-beta` flag or an organisation id. Set them in `compatible.headers`. The gateway sends them on every request to the endpoint, including the model list.

```yaml
spec:
  type: compatible
  compatible:
    baseURL: https://api.anthropic.com/v1
    apis:
      - messages
    apiKeySecretRef:
      name: anthropic
      key: apiKey
    headers:
      - name: anthropic-beta
        value: prompt-caching-2024-07-31
      - name: x-organization
        valueFrom:
          name: anthropic
          key: organization
```

**Fields**

- `name`: the header name.
- `value`: an inline value. Use it for values that are not sensitive.
- `valueFrom`: the name and key of a Secret. Set exactly one of `value` and `valueFrom`.
- At most 20 headers. Header names are case-insensitive and must be unique. A header can replace an SDK default such as `anthropic-version`.
- These names are rejected, in any case: `authorization`, `x-api-key`, `proxy-authorization`, `host`, `content-length`, `content-type`, `accept`, `transfer-encoding` and `connection`. Credentials come from `apiKeySecretRef`.
- Header values never appear in events. The values of a declared header appear in no status either.
- In a file only `compatible` providers take `headers`. In the console the Anthropic and OpenAI providers take them too.

## Register Ollama

Ollama serves all four APIs:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: InferenceProvider
metadata:
  name: ollama
spec:
  type: compatible
  models:
    - gpt-oss:20b
    - nomic-embed-text:latest
  compatible:
    baseURL: http://ollama.example.internal:11434/v1
    apis:
      - chatCompletions
      - responses
      - embeddings
      - messages
```

## Register AWS Bedrock

In the console, add **AWS Bedrock** and enter the region and an access key. A role to assume and its external id are optional. The console needs the access key: to use the identity of the server, such as an EC2 instance profile, or temporary credentials with a session token, or your own session name, use a file.

The same in a file:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: InferenceProvider
metadata:
  name: aus
spec:
  type: bedrock
  bedrock:
    region: ap-southeast-2
    assumeRoleARN: arn:aws:iam::123456789012:role/keelgate-bedrock
    externalID: keelgate
```

**Fields**

- `region`: the AWS region.
- `credentials.secretRef`: a Secret with `accessKeyID`, `secretAccessKey` and optional `sessionToken`. Omit it to use the credentials of the environment the gateway runs in, such as an instance profile when the host is an EC2 machine.
- `assumeRoleARN`: a role to assume, for example in another account. Optional.
- `externalID`: the external ID the role requires. Optional.
- `roleSessionName`: the session name. Optional. The default is `keelgate-inference-gateway`.

## Register Google Vertex AI

In the console, add **Google Vertex AI**, enter the location and give the JSON key of a service account. The project is the one in the key unless you name another. The key must be of the type `service_account`, with the usual Google token address. Fields that keelgate does not need are not stored. To use the Application Default Credentials of the server, use a file.

The same in a file:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: InferenceProvider
metadata:
  name: gcp
spec:
  type: vertexai
  vertexai:
    projectID: my-project
    location: us-central1
    anthropicLocation: us-east5
    credentialsSecretRef:
      name: vertex-sa
      key: key.json
```

**Fields**

- `projectID`: the Google Cloud project.
- `location`: the region.
- `anthropicLocation`: the region for Claude models. Optional.
- `credentialsSecretRef`: the Secret and key holding a service account key. Omit it to use the Application Default Credentials of the environment the gateway runs in, such as the service account of a Compute Engine machine.

## Register Azure AI

In the console, add **Azure** and enter the `https` endpoint of the resource and its API key. To call Azure through a proxy of the server, use a file.

The same in a file:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: InferenceProvider
metadata:
  name: eastus
spec:
  type: azure
  azure:
    endpoint: https://my-resource.openai.azure.com
    apiVersion: "2024-10-21"
    anthropicEndpoint: https://my-resource.services.ai.azure.com/anthropic
    apiKeySecretRef:
      name: azure-ai
      key: apiKey
```

**Fields**

- `endpoint`: the Azure OpenAI resource endpoint.
- `apiVersion`: the Azure OpenAI API version.
- `anthropicEndpoint`: the endpoint for Claude models. Optional.
- `apiKeySecretRef`: the Secret and key that hold the API key.

## Register a decision model

The gateway serves decision models at `POST /v1/systemone` in the System One API format.

In the console, add a **Compatible**, **TypeSafe** or **OpenRouter** provider under **Model Gateway**, **Catalog**, **Providers**, keep **Decisions** ticked, and choose **Offer a decision model** after you save. The rest of this section does the same with files.

In a file, add `systemone` to `apis` on any `compatible` provider whose endpoint serves that API. The gateway calls `<baseURL>/systemone`. Bedrock, Vertex AI and Azure do not serve `systemone`.

**Endpoint with decision models only**

Every model the provider lists is a decision model. This example registers TypeSafe:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: InferenceProvider
metadata:
  name: typesafe
spec:
  type: compatible
  displayName: TypeSafe
  compatible:
    baseURL: https://api.typesafe.ai/v1
    apis:
      - systemone
    apiKeySecretRef:
      name: typesafe
      key: apiKey
```

**Endpoint with chat and decision models**

For OpenRouter, add `systemone` to the `apis` of the provider that already serves its chat models:

```yaml
  compatible:
    baseURL: https://openrouter.ai/api/v1
    apis:
      - chatCompletions
      - responses
      - systemone
```

The gateway marks a model as a decision model when the endpoint's model list declares `decisions` in `architecture.output_modalities`. OpenRouter does. For an endpoint without that metadata, such as Ollama, list the decision models in `decisionModels`:

```yaml
  compatible:
    baseURL: http://ollama.example.internal:11434/v1
    apis:
      - chatCompletions
      - systemone
    decisionModels:
      - clef
```

A decision model is served only on `/v1/systemone`. Chat models are not served there.

**Offer the model**

Create a virtual model routed to the decision model and grant its scope, as in [Offer a model to agents](#offer-a-model-to-agents). `GET /v1/models` lists the virtual model with the `decision` capability. `GET /v1/models?capability=decision` lists only decision models.

**Call the model**

A call needs the `inference:invoke` scope and the model scope `inference:<family>:<name>:use`. The gateway replaces `model` with the target's model id and forwards the rest of the body unchanged:

```bash
curl -s https://<gateway>/v1/systemone \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "decide/jev",
    "state": {"subject": "Refund not received"},
    "questions": {"urgent": {"type": "noul", "instructions": "Is this urgent?"}}
  }'
```

- The route does not stream, and the request body limit is 10 MB.
- Each attempt times out after 15 seconds. A caller may set `X-Keelgate-Decision-Timeout` in whole seconds, up to `providers.maxDecisionTimeoutSecs` in `config/cmd.inference-gateway.yaml` of the bundle (60 by default). A value that is not a positive whole number returns 400. A timeout, a 429 or a 5xx from the endpoint fails over to the next route in the virtual model.
- A successful response carries the usage row's ID in `X-Keelgate-Usage-Id` and its estimated cost in `X-Keelgate-Cost-USD`. `X-Keelgate-Cost-USD` is absent when the model has no price.
- An endpoint 400 or 422 returns with the endpoint's message. An endpoint 401 or 403 returns 503 `provider_error`.
- Errors use the gateway's envelope (`code`, `message`).

## Reach a model server on your network

The gateway can call any address and port that the `inference-gateway` container can reach. For a server on the same host, such as Ollama, use `baseURL: http://host.docker.internal:11434/v1`.

Docker Desktop resolves that name. On Linux, add it in a `compose.override.yaml` next to `compose.yaml`, and make the model server listen on an address that containers can reach:

```yaml
services:
  inference-gateway:
    extra_hosts: ["host.docker.internal:host-gateway"]
```

```powershell
docker compose up -d
```

## Check a provider

`keelgate apply` checks the file and stores the provider. The gateway then builds it. A missing Secret or key shows in the provider's health, not in the output of `keelgate apply`:

```bash
curl -s -H "Authorization: Bearer $TOKEN" https://api.<host>/v1/catalog/providers | jq '.data[] | {name, status, error}'
```

Provider health shows the model count, the last discovery and any upstream error. It appears in:

- the dashboard: **Catalog**, **Providers**
- the API: `GET /v1/catalog/providers`
- the keelgate MCP tool: `models.providers.status`

## Offer a model to agents

1. Find the model under **Provider Catalog**.
2. Create a virtual model routed to it, on the Catalog page or with `models.virtual.create`.
3. Grant `inference:<family>:<name>:use`.

To keep virtual models in files, declare a `VirtualModel` as described in [Declarative resources](declarative-resources.md#offer-a-model).

## List models by capability

`GET /v1/models` accepts an optional `capability` parameter. It keeps models whose capabilities include any requested value. Repeat the parameter or separate values with commas. Valid values are `chat`, `embedding`, `image`, `video`, `rerank`, `audio` and `decision`. An unknown value returns `400` with code `invalid_request`. Without the parameter the list is unchanged.

```bash
curl -H "Authorization: Bearer $TOKEN" "$API/v1/models?capability=embedding"
```

## Reasoning effort

`GET /v1/models` lists in `reasoning_efforts` the levels of `low`, `medium`, `high`, `xhigh` and `max` that a model takes, lowest first. A model without the field takes none. A virtual model takes the levels that every enabled route takes. Claude models are decided by their family and version. Other models are decided by the catalog that prices are read from, and a gpt-5 or o-series model it does not list takes `low`, `medium` and `high`. A provider model whose ID names no model, such as a Bedrock application inference profile or an Azure deployment with a name of its own, is read as a model the catalog does not know.

## Connect a coding tool

People connect their own Claude Code, Codex or OpenCode under **Model Gateway**, **Setup**. They choose the tool, the system (macOS or Linux, Windows) and a model. keelgate creates an API key and shows one command that holds it. The command is shown once, and the page then shows when the first request with the key has arrived.

- The list offers the models that serve the API the tool speaks: Messages for Claude Code, Responses for Codex and Chat Completions for OpenCode.
- The key needs `inference:invoke`, `inference:list` and `inference:<family>:use` for the model's family, so a person can make one only if they hold those scopes. It is named after the tool and the system and expires after 90 days unless another choice is made.
- On macOS and Linux the command writes to `~/.zshrc` or `~/.bashrc`, between marker lines, and for Codex and OpenCode also to their config. On Windows it sets user environment variables. Running it again replaces what it wrote.
- It changes nothing when a setting it would write is already there, and prints what to add instead.
- For a model that takes a [reasoning effort](#reasoning-effort), the command also writes what lets the tool offer its levels: `CLAUDE_CODE_ALWAYS_ENABLE_EFFORT=1` for Claude Code, which you change with `/effort`; `model_reasoning_effort = "medium"` for Codex, when the model takes `medium` and `config.toml` has no such key of your own; and one variant for each level for OpenCode, which `Ctrl+T` cycles through.
- The key stays in the shell's history. Revoke it under **Keys** if others can read that history.

**Set it up by hand** on the same page lists the files to edit, also for VS Code.

## Prices

- Bedrock, Vertex AI and Azure: synced automatically.
- `compatible` endpoints that publish prices in `/models`, such as OpenRouter: synced on each discovery.
- Other endpoints, such as Ollama, vLLM and TypeSafe: set a price override per model, on the Catalog page or with `models.pricing.set_override`. An override applies at the next pricing refresh, up to an hour later.

An unpriced model records a cost of zero and does not count against budgets.

An override always wins over a synced price.

## Reference

- [Inference gateway](../architecture/inference-gateway.md): routing and the model catalogue.
- [Inference providers](../adr/2026-10-01-crd-inference-providers.md) and [Docker runtime](../adr/2026-12-15-docker-runtime.md): the design and its decisions.
