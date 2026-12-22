# Local tenant resources

Resources for the local example tenant. `make up` applies two of these folders with `keelgate apply` after the stack is healthy. The stack, the images and the settings are described in [docs/contributing/local-development.md](../../docs/contributing/local-development.md) and [deploy/compose](../compose/README.md).

## Directory structure

| Folder | Holds | Applied by `make up` |
|---|---|---|
| `tenants/` | The `KeelgateTenant` files | Yes |
| `declarative/` | [Examples of the common resource kinds](declarative/README.md) | Yes |
| `connections/` | A `Connection` to a Kubernetes cluster you own | No, it needs a real token |
| `integrations/` | A GitHub `Integration` | No, it needs a real GitHub App |
| `marketplace/` | A `SkillMarketplace` | No, it needs a real GitHub App |

## Add or change a tenant

Add or edit a `KeelgateTenant` file in `tenants/`, then run `make up`. [Tenants](../../docs/guides/tenants.md) describes the fields.

## Use an example that needs a credential

1.  Copy the file into `declarative/` under a new name. Do not commit the copy.
2.  Fill in its values.
3.  Add a `Secret` document to the copy for each secret it names and does not define. [Give a resource a secret](../../docs/guides/declarative-resources.md#from-a-secret-document) shows the format. The comment at the top of each file names the secrets. A value can also be a file under `deploy/compose/declared-secrets/<owner>/<name>/<key>`, which Git ignores.
4.  Run `make up`.

A resource whose secret is missing is refused, and `make up` ends with an error that names it. The other resources are still applied.
