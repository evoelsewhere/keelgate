# Cloud Model Providers and Extra Headers in the Console - Product Requirements Document

**Status:** Approved  
**Created:** 2026-12-24  
**Last Updated:** 2026-12-24  
**Owner:** khuonghung  
**Stakeholders:** Admins who connect model providers, people who write triggers

---

## 1. Problem

An admin adds Anthropic, OpenAI and compatible endpoints in the console. Three things still need a file and a run of `keelgate apply`:

- A provider of AWS Bedrock, Google Vertex AI or Azure. Many companies may use models only through their cloud, so for them the console offers nothing.
- An extra request header, such as `anthropic-beta`, on an Anthropic, OpenAI or compatible provider.
- How long a run that a trigger starts may stay idle. An agent has this setting in the console and a trigger does not.

## 2. Goals

- An admin adds, tests, edits, disables and deletes a Bedrock, Vertex AI or Azure provider in the console, and replaces its credential.
- An admin sets extra headers on the providers that take them.
- A person sets the idle time of a trigger when they create it and later.
- A provider from a file stays as it is, read-only in the console.

## 3. Non-Goals

- The cloud identity of the server itself, such as an EC2 instance profile. It stays a choice of the operator, in a file.
- Temporary AWS credentials, a custom session name and secret header values. They stay in files.
- Workload identity federation for Google and Entra ID sign-in for Azure.

## 4. What the person sees

**Add provider** shows three more cards: AWS Bedrock, Google Vertex AI and Azure. Each asks only for what it needs.

| Provider | Asks for | Optional |
| --- | --- | --- |
| AWS Bedrock | Region, access key id, secret access key | Role to assume, external id |
| Google Vertex AI | Location, service account key as a file or text | Project, taken from the key; location of Claude models |
| Azure | Endpoint, API key | API version, filled in; endpoint of Claude models |

**Test connection** says whether the credential works and how many models it finds. After saving, the person chooses the models to offer, as for every provider.

**More settings** on the Anthropic, OpenAI and compatible cards holds extra headers as name and value. The text says that everyone who can read the catalog sees them, so they are not for secrets.

The provider's page shows its settings, **Edit** and **Replace credential**. It names the credential as the vendor does: access key, service account key or API key. A stored credential is never shown.

The **Delivery** step of a trigger and the trigger's page gain **Idle timeout**, in the words of an agent's setting. Empty takes the default of the install.

## 5. Success

- An admin adds each of the three providers without a file, and an agent runs on one of its models.
- No credential appears in a response, an event, a log or a span.
- A person cannot use a form to send a stored credential, or the server's own, to an address of their choice.

See also [Console Setup](console-setup.md), [Register an inference provider](../guides/register-inference-provider.md) and the [ADR](../adr/2026-12-24-console-cloud-providers.md).
