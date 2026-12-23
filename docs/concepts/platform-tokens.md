# Platform tokens

In keelgate, people, agents, triggers and personal access tokens all authenticate with the same kind of token: a JWT signed by keelgate's identity service. Every keelgate service verifies it. Policy evaluates a person's token and an agent's token in the same way. The token identifies its holder and carries no permissions. Policy looks up the holder's grants and roles on every request. See [identity](identity.md) for the identity models these tokens represent.

## The token

A platform token is a short-lived JWT signed by the identity service. Every service verifies its signature against the identity service's published keys before trusting it.

| Claim | Holds |
| --- | --- |
| Subject | Who the token belongs to: a person's identity provider subject, an agent's principal ID (`agent:<tenant>/<slug>`), or a trigger's ID |
| Principal type | `HUMAN`, `AGENT`, `SERVICE`, `SYSTEM` or `PAT`. `SYSTEM` is a keelgate service acting for the platform |
| Tenant | The tenant the principal belongs to |
| Identity source | How the identity was proven: federated through an identity provider, attested by the platform from a container's network address, or issued by keelgate |
| Claims | A person's email and roles from their identity provider, or an agent's slug, agent type, instance and kind and, from a sandbox, its run ID |

A person's token, decoded:

```json
{
  "iss": "keelgate",
  "aud": "keelgate-platform",
  "sub": "00u1a2b3c4d5",
  "iat": 1792000000,
  "exp": 1792000900,
  "keelgate": {
    "principal_type": "HUMAN",
    "tenant_id": "keelgate",
    "identity_source": "FEDERATED",
    "display_name": "Sam Carter",
    "claims": {
      "email": "sam@keelgate.example",
      "issuer": "https://login.keelgate.example",
      "roles": "engineers,keelgate-builder"
    }
  }
}
```

An agent's token, requested from one of its sandboxes:

```json
{
  "iss": "keelgate",
  "aud": "keelgate-platform",
  "sub": "agent:keelgate/coder",
  "iat": 1792000000,
  "exp": 1792000900,
  "keelgate": {
    "principal_type": "AGENT",
    "tenant_id": "keelgate",
    "identity_source": "ATTESTED",
    "display_name": "coder",
    "claims": {
      "agent_slug": "coder",
      "agent_type_id": "5d0a7c3e",
      "instance_id": "9b1c44e0f2a7",
      "instance_kind": "sandbox",
      "run_id": "7f3e2a10"
    }
  }
}
```

## How each principal gets a token

| Principal | Gets its token by | Lifetime |
| --- | --- | --- |
| Person | Signing in through the tenant's identity provider. The console keeps the token server-side and refreshes it before it expires. | 15 minutes, refreshed for up to 7 days |
| Agent | The enforcement proxy exchanging the container's registered instance with the identity service. The proxy attaches the token to every outbound request. | 15 minutes, re-exchanged before it expires |
| Personal access token | A person creating one with chosen scopes, each covered by their own access | 90 days by default, at most 365 |
| Trigger | The triggers service requesting a token for the trigger or its source | 2 minutes |

An agent never sees its token. The enforcement proxy holds the token and adds it to requests as they leave the container's network. A sandbox makes its requests as the same agent. keelgate attributes each of its requests to the run named in its token.

## Using a personal access token

Send the token as it was issued, with its `keelgate_` prefix, as the bearer of any keelgate API. The model gateway also takes it in `x-api-key`.

```bash
curl -H "Authorization: Bearer $KEELGATE_API_KEY" https://api.<host>/api/v1/agent-types
```

The scopes you chose for the token decide what it can do. Your roles do not count, so a token can do less than you. Choose only the scopes the tool needs.

A token cannot create, change or revoke tokens, change your preferences or link your accounts. Reading a user's profile, your own included, needs `identity:users:read`. A run of a [delegated agent](identity.md#delegated-agents) that a token starts acts with your access, not with the token's scopes.

## Revoking a token

Signing out revokes the access token and the refresh token of that session. Revoking a personal access token revokes it. Every service refuses a revoked token with 401 from the first request after the revocation succeeded, and the other sessions of the person stay signed in.

The identity service keeps the IDs of revoked tokens in Redis until the tokens expire, and each service looks a token up there. While Redis does not answer, a token that is otherwise valid is accepted and the failure is logged. A token that is not revoked works until it expires.

## Delegation

A run of a [delegated agent](identity.md#delegated-agents) carries a second token alongside the agent's platform token. In the delegation token, `sub` is the person who started the run, `act.sub` is the agent, and `run_id` is the run it can be used for. keelgate mints it when the person starts the run, the enforcement proxy attaches it to the run's requests, and keelgate revokes it when the run ends.

```json
{
  "iss": "keelgate",
  "aud": "keelgate-platform",
  "sub": "00u1a2b3c4d5",
  "delegator_principal_type": "HUMAN",
  "act": { "sub": "agent:keelgate/reviewer" },
  "run_id": "9c41d7e2",
  "tenant_id": "keelgate",
  "iat": 1792000000,
  "exp": 1792003600
}
```

Policy allows a delegated request only when the agent's own grants cover it and the person's live access also covers it. The person's access is checked on every request. Removing a person's access also removes it from their delegated runs. A delegation token for one run cannot be used for another.

## Related decisions

- [Unified identity model](../adr/2026-03-05-unified-identity-model.md)
- [Delegated agent identity](../adr/2026-07-23-delegated-agent-identity.md)
