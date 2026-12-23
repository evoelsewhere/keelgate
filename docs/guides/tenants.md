# Tenants

A tenant is keelgate's unit of separation. It can represent an organisation, a set of teams or a team. Each tenant has its own users, agents and resources. Platform administrators can manage across tenant boundaries. Tenant admins control their own tenancy only.

You do not have to run more than one. A single tenant is enough when you do not need separation between groups of users or workloads. Run several when you host distinct organisations, or teams that must not reach each other's agents, credentials and data.

A tenant is isolated on several axes:

- **Network:** the tenant's agent and sandbox containers run on their own Docker network, `keelgate-t-<tenant>`. The network has no route out. The enforcement proxy is the only way to reach anything else.
- **Identity:** an agent's identity names its tenant. Each tenant has its own certificate authority, which only its own sandboxes trust. People get tenant-scoped principals.
- **Policy:** grants and roles are scoped to the tenant.
- **Configuration:** a tenant's connections, MCP servers, skill marketplaces and OAuth clients apply only to it.

Users reach their tenant by email domain. When someone signs in, keelgate routes them to the tenant whose `emailDomains` claim their address, and authenticates them through that tenant's OIDC client.

The following guide assumes keelgate is already installed. See [Deploying keelgate](deployment.md) for the install.

## Configure a tenant

Declare a `KeelgateTenant` in the [declared directory](declarative-resources.md#where-the-files-live), for example in `example/tenant.yaml`:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: KeelgateTenant
metadata:
  name: example
spec:
  displayName: Example Organisation
  active: true

  oidc:
    issuerURL: https://idp.example.com/oauth2/default
    clientID: keelgate-production
    clientSecretRef:
      name: keelgate-example-oidc
    scopes: [openid, profile, email, groups]
    emailDomains: [example.com]

  admins:
    groups: [engineering-leads]
    emails: [ana@example.com]
```

- **`metadata.name`:** the tenant's ID. It uses lowercase letters, digits and hyphens, and has at most 47 characters.
- **`oidc.issuerURL`:** the identity provider. The `identity` service must be able to reach it.
- **`oidc.clientID`:** the client registered with the provider. Register `https://<host>/auth/callback` as its redirect URI.
- **`oidc.clientSecretRef`:** the Secret that holds the client secret. Leave it out for a public client.
- **`oidc.scopes`:** `openid`, `profile` and `email` when unset. Add `groups` when your provider sends group membership that way, as Dex and Okta do. Okta also needs a groups claim on the application.
- **`admins`:** who gets the `platform-admin` role. See [Admins](#admins).
- **`events.retentionDays`:** how long the tenant's events are kept. Unset uses the [platform setting](white-labelling.md#change-it-in-the-console) `event_retention_days`, or `retention.defaultDays` in `config/cmd.keelgate-events.yaml` of the bundle when you add it there, and 30 without either.
- **`managesPlatform`:** `true` lets this tenant's admins change the settings that hold for every tenant: the product name, the theme, the days events are kept and the environment sizes. An install with one tenant needs none. At most one tenant may set it, and with several tenants and none set, nobody can change them through the API.
- **`apiAuthoring`** and **`budget`:** see [Lock a tenant](declarative-resources.md#lock-a-tenant).

### Admins

A new organization has no access rules of its own, so name its first admins here. Without them, only a person in a provider group or role called exactly `platform-admin` can administer it.

| List | Names | Matches |
| --- | --- | --- |
| `groups` | Groups or roles at the provider | A value of the `roles` or `groups` claim, exactly |
| `emails` | Email addresses | The `email` claim, without case, and only when the ID token says `email_verified: true` |
| `subjects` | The provider's own IDs of people | The `sub` claim, exactly |

`subjects` is for a provider that sends no verified email and no groups. Microsoft Entra ID sends no `email_verified`, so use `subjects` there, or `groups` with its app roles or group IDs. Each list takes up to 50 entries of up to 255 characters, without commas.

An admin of one organization gets no role in another. A change takes effect at the person's next sign-in: a session that is renewed keeps the roles it has, as it does when someone leaves a group at the provider. The `identity` log says `listed admin signed in`, with the tenant, the `sub` and which list matched.

### The client secret

The client secret belongs to the platform, under the key `OIDC_CLIENT_SECRET`. Put it in a file:

```
/etc/keelgate/secrets/keelgate-system/keelgate-example-oidc/OIDC_CLIENT_SECRET
```

[Give a resource a secret](declarative-resources.md#give-a-resource-a-secret) describes the layout and the other way to supply it.

One line break at the end of the file is not part of the secret. When a run does not find the secret of a tenant that could sign in before, it keeps the last one while `issuerURL` and `clientID` are unchanged, names the tenant and the Secret, and exits with `1`.

## Apply it

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

A public client needs no secret:

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

The command registers the tenant with the platform services, and `keelgate-agents` creates its network. Check both:

```powershell
docker network inspect keelgate-t-example --format '{{.Internal}}'   # true
docker compose logs identity
```

Then sign in at `https://<host>` with an account of the tenant.

Next, [give people access](#give-people-access), and define the tenant's agents and triggers as [declarative resources](declarative-resources.md).

## Give people access

Everyone at the provider whose email domain reaches the tenant can sign in, but a person without any role sees **No pages to open** and can do nothing.

A person who runs agents needs two things:

1.  A role to use the console and start runs, such as the built-in [`keelgate-user`](policy-and-roles.md#built-in-roles).
2.  A role with a model scope, such as `inference:anthropic:use`. No built-in role but `platform-admin` has one.

A role reaches the people whose provider group or role has its name. So put people in a group `keelgate-user`, and add a role of your own with the model scope under **Policy > Roles**, named like a group they are in. When your provider sends no groups, write a [grant](policy-and-roles.md#grants-and-roles) for each person instead. See [Policy and roles](policy-and-roles.md).

## Suspend or remove a tenant

| Change | Happens |
| --- | --- |
| Set `active: false` | Nobody can sign in to the tenant. Its declared items are deleted, and its network stays. Set `active: true` to declare them again. |
| Remove the `KeelgateTenant` and its resources | The tenant's declared items are deleted, then its network. The network stays while an item is left or an agent or sandbox container still runs. The command then reports the error or a deferred delete. Run it again later. |

Run `keelgate apply` after either change.

A run remembers a removed or suspended tenant in `removed-tenants.json`, in its output directory, until none of its items is left. A later run finishes the clean-up, also after a service was away or a run with `--prune=false`.

## Share an email domain

Each email domain reaches one tenant by default. When two tenants claim one domain, the files do not load and nothing is applied. The error names both tenants.

Several tenants can share a domain when they use the same `issuerURL` and `clientID` and each one sets a `claimBinding`. keelgate signs a person in to the tenant whose binding matches their ID token.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: KeelgateTenant
metadata:
  name: engineering
spec:
  displayName: Engineering
  oidc:
    issuerURL: https://idp.example.com/oauth2/default
    clientID: keelgate-production
    scopes: [openid, profile, email, groups]
    emailDomains: [example.com]
    claimBinding:
      claim: groups
      values: [engineering]
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: KeelgateTenant
metadata:
  name: sre
spec:
  displayName: SRE
  oidc:
    issuerURL: https://idp.example.com/oauth2/default
    clientID: keelgate-production
    scopes: [openid, profile, email, groups]
    emailDomains: [example.com]
    claimBinding:
      claim: groups
      values: [sre]
```

With two tenants in the directory, every other tenant resource needs [`metadata.namespace`](declarative-resources.md#say-which-tenant-owns-it).

keelgate chooses the tenant in three steps:

1.  It reads the domain from the ID token's `email` claim and keeps the tenants on the same issuer and client that list the domain in `emailDomains`. Without an `email` claim, it keeps only the tenant the person signed in to.
2.  It checks each tenant's binding against the token. A string claim must equal one of `values`, and a list claim such as `groups` must contain one of them.
3.  It signs the person in to the tenant that matches. When several match, it uses the tenant the sign-in asks for if that tenant is among them.

A person who matches no tenant gets a 403. A person who matches several tenants picks one on the sign-in page and switches between them from the dashboard. A switch signs in again with the identity provider and succeeds only when the person still matches the target tenant. It ends the session it replaces.

Choose the tenant for a CLI sign-in with `--tenant-id`. When the account matches several tenants and `--tenant-id` names none of them, the script prints the matches and asks for a re-run with one of them. The API returns this case as a 409 whose `details.tenants` lists each match's `id` and `display_name`.

```bash
./scripts/auth-device.sh --tenant-id sre
```
