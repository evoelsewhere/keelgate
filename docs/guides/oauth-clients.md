# OAuth clients

keelgate exposes an OAuth authorization server. A hosted application can send its users to keelgate to sign in and receive a token to act on their behalf against keelgate's APIs. An `OAuthClient` pre-registers that application: its client ID and the exact redirect URIs keelgate will return users to.

Every client is public and uses PKCE. A platform owner registers an `OAuthClient` in a file. The app does not register itself at run time. Unlike dynamically-registered clients, it may declare non-loopback HTTPS redirect URIs.

The following guide assumes keelgate is already installed. See [Deploying keelgate](deployment.md) for the install.

## Configure an OAuth client

Declare an `OAuthClient` in the [declared directory](declarative-resources.md#where-the-files-live):

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: OAuthClient
metadata:
  name: example-app
spec:
  clientId: example-app
  clientName: Example App
  redirectUris:
    - https://app.example.com/auth/callback
    # Loopback redirect for local development (RFC 8252 exact-match exception).
    - http://localhost:3000/auth/callback
```

- `clientId`: the identifier the app presents at the authorize and token endpoints. It must be unique across the whole authorization server, since the identity service resolves clients by client ID alone, not per tenant.
- `clientName`: the display name shown on the consent screen. Optional.
- `redirectUris`: the exact permitted redirect URIs. The authorize endpoint requires an exact string match, with no prefix or wildcard, which is what makes non-loopback URIs safe. At least one is required. A URI uses `https`, or `http` on `localhost`, `127.0.0.1` or `::1`.

## Apply it

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

The identity service picks the client up without a restart. A client that is not accepted gets a line with the reason:

```
Refused OAuthClient example/example-app: redirect URI "http://app.example.com/callback" must be https, or http on a loopback host
```

Two clients with one `clientId` do not load, even in different tenants.

## Add a client in the console

A `platform-admin` can add a client on the **Applications** tab of the **Policy** page (`/policy/overview?tab=applications`).

1. Choose **Add application**.
2. Enter the client id, the name people see when they allow it, and the redirect addresses, one per line.
3. Save.

Open an application to **Edit** or **Delete** it. The client id does not change. An application of a file says **Managed in files** and cannot be changed here.

## Add a client through the API

A `platform-admin` can add a client without a file, with `POST /api/v1/oauth-clients`:

```json
{"name": "example-app", "client_id": "example-app", "client_name": "Example App",
 "redirect_uris": ["https://app.example.com/callback"]}
```

`PATCH /api/v1/oauth-clients/{name}` changes the name on the consent page and the redirect URIs, with the `version` of the item. The `client_id` does not change. `DELETE` removes the client, and people signed in through it stay signed in until their token expires. A `client_id` is unique in the whole install. When a file later declares the same one, the file wins. The routes need `platform:oauth-clients:read` and `platform:oauth-clients:write`, and a tenant whose `apiAuthoring` is `Disabled` refuses the writes.

To remove a client, delete its file and apply again.

See [identity](../architecture/identity.md) for keelgate's identity and token model.
