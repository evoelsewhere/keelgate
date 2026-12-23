# Secrets

Secrets are values that, if leaked, would need a security incident response: passwords, API keys, tokens, certificates, private keys. They never go in YAML config files or version control.

keelgate has three kinds, and each reaches the platform its own way:

| Kind | Where you put it | How it reaches a service |
| --- | --- | --- |
| [Platform settings](#platform-settings), such as the database password | `.env` next to `compose.yaml` | Environment variable |
| [Keys and credentials of the platform](#files), such as the signing key | A file on the host | Compose mounts it at `/run/secrets/` |
| [Secrets of declared resources](#secrets-of-declared-resources), such as a GitHub App key | A file for each value, or a `Secret` document | `keelgate apply` writes it to the `registry` volume |

## Platform settings

Set these in `.env`. The bundle does not start without them.

| Variable | Used by | Holds |
| --- | --- | --- |
| `DB_PASSWORD` | Postgres and every service with tables | The Postgres password. Postgres stores it in its volume at first start. |
| `REDIS_PASSWORD` | Redis and the services that use it | The Redis password |
| `BFF_SESSION_SECRET` | `frontend` | Signs the console's session cookie. 32 characters or more. |
| `KEELGATE_TRIGGERS_ENCRYPTION_KEY` | `triggers` | Encrypts stored webhook signing secrets. Base64 of exactly 32 bytes (`openssl rand -base64 32`). A new key cannot read the old values. |
| `KEELGATE_SECRETS_ENCRYPTION_KEY` | `inference-gateway`, `agents`, `config-sync`, `egress-gateway`, `identity`, `skills-service`, `tool-gateway`, `tool-gateway-publisher` | Seals the credentials added in the console: provider API keys and the credentials of integrations, connections and MCP servers. Base64 of exactly 32 bytes (`openssl rand -base64 32`). A new key cannot read the old values: enter each one again. |

## Files

Set the path of each file in `.env`. Compose mounts them read-only, and services read them as user `65532`.

| Variable | Default | Holds |
| --- | --- | --- |
| `KEELGATE_SIGNING_KEY_FILE` | `../../secrets/signing.key` | The RSA private key that signs platform tokens |
| `KEELGATE_CONFIG_CREDENTIAL_FILE` | `../../secrets/config.credential` | The credential `keelgate apply` presents to identity |
| `KEELGATE_COMPONENT_CREDENTIALS_DIR` | `../../secrets/components` | One credential for each platform service that calls another |
| `KEELGATE_COMPONENT_VERIFIER_FILE` | `../../secrets/component-credentials.json` | The digests identity checks those credentials against |
| `KEELGATE_TLS_CERT`, `KEELGATE_TLS_KEY` | `../../secrets/tls.crt`, `../../secrets/tls.key` | The certificate chain and key of the ingress |

`gen-component-credentials.sh <dir>` writes the config credential, the component credentials and the digests. It never replaces a file that exists. To rotate one, delete it, run the script again and recreate the services with `docker compose up -d --force-recreate`.

### The signing key

Identity reads the key from `KEELGATE_TOKEN_SIGNING_KEY_FILE`, which the bundle sets. `KEELGATE_TOKEN_SIGNING_KEY` with the PEM text itself is the fallback. Without either, identity does not start. `KEELGATE_ALLOW_EPHEMERAL_KEY=true` makes it generate a key that is lost at the next start. Use that for tests only.

A new signing key makes every issued token invalid. People sign in again.

## Secrets of declared resources

A resource names a secret as a `{ name, key }` pair and never holds the value. [Give a resource a secret](../guides/declarative-resources.md#give-a-resource-a-secret) describes how to supply one, as a file or as a `Secret` document.

| Resource | Field | Holds | Key |
| --- | --- | --- | --- |
| `KeelgateTenant` | `oidc.clientSecretRef` | The OIDC client secret. Leave it out for a public client. | `OIDC_CLIENT_SECRET` |
| `InferenceProvider` | `apiKeySecretRef`, `credentials.secretRef`, `credentialsSecretRef`, `headers[].valueFrom` | The provider's API key, AWS keys, service account key or a header value | You choose. Bedrock takes `accessKeyID`, `secretAccessKey` and optional `sessionToken`. |
| `Connection` | `secretRef`, `secretKey` | The credential of the connected system | You choose |
| `MCPServer` | `auth.headers[].secretRef` | The value of a request header | You choose |
| `SkillMarketplace` | `github.app.privateKeySecretRef` | A GitHub App's private key | You choose |
| `TriggerSource` | `signingSecretRef` | The secret deliveries are signed with | You choose |
| `Integration` | See below | The credentials of the outside system | You choose |
| `SandboxImage` | `pullSecretRef` | Registry credentials | `.dockerconfigjson` |

An [`Integration`](../guides/integrations.md) names these:

- **GitHub:** the App's private key (`github.privateKeyRef`) and webhook secret (`github.webhookSecretRef`).
- **Slack:** the app's signing secret (`slack.signingSecretRef`) and bot token (`slack.botTokenRef`).
- **Plane:** the workspace API token (`plane.apiTokenRef`) and webhook secret (`plane.webhookSecretRef`).
- **GitLab:** the service account token (`gitlab.tokenRef`) and webhook signing token (`gitlab.webhookSecretRef`).
- **Atlassian:** the service account API key (`atlassian.apiKeyRef`) and webhook secret (`atlassian.webhookSecretRef`).
- **Account linking:** the OAuth client secret (`accountLinking.clientSecretRef`).

### Where the values are stored

`keelgate apply` writes most values into the `registry` volume as files that only user `65532` can read. The services mount the volume read-only. A value that no resource names is deleted at the next apply. Two kinds are stored elsewhere:

- The signing secret of a trigger source is encrypted with `KEELGATE_TRIGGERS_ENCRYPTION_KEY` and stored in Postgres.
- The registry credentials of a sandbox image are used to check and download the image and are not stored.

The files of an integration, connection or MCP server added in the console are [sealed](#credentials-added-in-the-console). `keelgate apply` leaves them alone.

Every platform service that mounts the `registry` volume can read all of it. Agent and sandbox containers never mount it.

## Credentials added in the console

An API key added in the console is encrypted with AES-256-GCM under `KEELGATE_SECRETS_ENCRYPTION_KEY` and stored in Postgres with the provider. Each value is bound to its provider, so a value copied to another row does not open. The API can write and replace a key and never returns it. No event, log line or error carries it, and an upstream error that repeats it is removed.

The credentials of an integration added in the console are sealed the same way:

- `keelgate-agents` stores them in Postgres, each bound to its tenant, integration and field.
- `config-sync` sends the webhook secret to `triggers`, which encrypts it with its own key, and writes the private key and the client secret to the `registry` volume sealed, each bound to its file. `egress-gateway` and `identity` open them when they use them.

The credentials of a connection or MCP server added in the console are sealed the same way. `config-sync` writes them to the `registry` volume sealed, each bound to its file, and `egress-gateway` and both tool gateway services open them when they use them. Without `KEELGATE_SECRETS_ENCRYPTION_KEY`, or with another key, only the sealed files fail: the call is refused and the log names the server and the header, never the value.

A provider or integration whose credential does not open shows "The credential cannot be read. Enter it again." Others keep working.

## Local development

`make setup` generates a `.env` at the repository root. It is gitignored. The Postgres and Redis passwords are fixed local defaults, `keelgate`. The other three are generated with `openssl rand`. Nothing needs editing. `.env.example` lists the optional overrides.

`make up` creates the files under `secrets/`, which is gitignored too: the signing key, the config credential, the component credentials and the TLS files.

```bash
make gen-signing-key          # writes a new secrets/signing.key
```

Dex signs the local test user in against `glauth`, a small LDAP server. The user is `dev@local.keelgate.evoelsewhere.asia` with the password `password`. `GLAUTH_DEV_PASSWORD_HASH` in `.env` replaces the password: it is the SHA-256 of the new one.

## Read a secret in code

Read secrets from the environment with `os.Getenv`, or from the file an environment variable names. Never store them in a config struct that YAML fills.

```go
key := os.Getenv("KEELGATE_TRIGGERS_ENCRYPTION_KEY")
if key == "" {
    return fmt.Errorf("KEELGATE_TRIGGERS_ENCRYPTION_KEY is required")
}
```

Fail at startup when a required secret is missing.

## Add a new secret

1.  Read it in the service with a check that fails at startup.
2.  Pass it to the service in `deploy/compose/compose.yaml`: as an environment variable with `${NAME:?set NAME in .env}`, or as a Compose secret for a file.
3.  Document it in `deploy/compose/.env.example`.
4.  Generate it for development in the `env` or `up` target of the `Makefile`.
5.  Add it to the tables above.

## Reference

- [Configuration](../contributing/configuration.md): YAML configuration for values that are not secret
- [Local development](../contributing/local-development.md): the full local setup
- `SECURITY.md`: how to report a vulnerability
