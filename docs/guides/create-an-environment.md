# Create an environment

An environment defines the [sandbox](../concepts/sandboxes.md) an agent runs its commands, builds and tests in. Each environment has a sandbox image, a size, and the egress hosts and connections agents get with it. Creating, editing and deleting environments needs `agents:environments:write`. Of the built-in roles, only `platform-admin` holds it.

## Choose an image

Every tenant has these images. Nothing needs to be registered:

| Image | Includes |
| --- | --- |
| `keelgate-base` | Command-line tools, Go and Python |
| `keelgate-go` | `keelgate-base` plus golangci-lint, buf and protoc |
| `keelgate-python` | `keelgate-base` plus ruff and pytest |
| `keelgate-node` | `keelgate-base` plus Node LTS and pnpm |

## Register a sandbox image

To give agents your own toolchain, build an image on `keelgate-sandbox-base` and register it.

```dockerfile
FROM ghcr.io/evoelsewhere/keelgate-sandbox-base:<version>
USER 0
RUN apt-get update && apt-get install -y --no-install-recommends postgresql-client \
    && rm -rf /var/lib/apt/lists/*
USER 100:100
```

- Install tools into system paths such as `/usr/local/bin`. A sandbox mounts its own `HOME` at run time, so files baked into `/home/keelgate` are not available there.
- Do not override the base image's command, the server keelgate sends commands to.

Declare the image as a `SandboxImage` in the [declared directory](declarative-resources.md#where-the-files-live):

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: SandboxImage
metadata:
  name: custom-team-go
spec:
  image: ghcr.io/example-org/sandbox-go:1.4.0
  description: Go with buf and golangci-lint.
```

Then run `keelgate apply`:

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

keelgate reads the image from its registry and checks it:

| Check | When it fails |
| --- | --- |
| The image runs as `USER 100` or `100:<gid>`. A user name such as `keelgate` is rejected. | refused |
| The image carries the `io.keelgate.sandbox.base` label, which the base image sets | refused |
| The registry can be read | pending, with the registry's error |

A valid image is pinned to its digest, and every sandbox runs that digest. A new push to the same tag takes effect at the next `keelgate apply`. The environment form in the console lists the tenant's images and says why an invalid one cannot be used. `GET /api/v1/sandbox-images` returns the same list.

The names of the four built-in images are taken.

### Private registries

Put the registry credentials in a [Secret](declarative-resources.md#give-a-resource-a-secret) under the key `.dockerconfigjson`, and name it in `spec.pullSecretRef`. The value is the content of a Docker `config.json`. As a document:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: example-registry
stringData:
  .dockerconfigjson: '{"auths": {"ghcr.io": {"username": "example-bot", "password": "<token>"}}}'
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: SandboxImage
metadata:
  name: custom-team-go
spec:
  image: ghcr.io/example-org/sandbox-go:1.4.0
  pullSecretRef:
    name: example-registry
```

`keelgate apply` checks the image with the credentials, and the engine then downloads it in the background. A sandbox that starts before the download ends waits for it. keelgate does not store the credentials. If you delete the image from the host, run `keelgate apply` again to download it.

`docker compose logs agents` shows a download that fails.

### Download an image ahead of its first use

The engine downloads a public image when the first sandbox needs it. Set `spec.warm: true` to have `keelgate apply` download it instead, so that the first start is as quick as the next.

keelgate also downloads the warm images the host is missing each time the `agents` service starts, one after the other. A private image comes back only with the next `keelgate apply`, because its credentials are not stored.

The console marks an image as **Warm** when the host holds it, however it got there.

## Create the environment

Open **Environments** and choose **New environment**. Start from an image, or copy an existing environment and change what you need.

- **Name and description:** agents read the description when they choose an environment. Mention the repositories or tasks it is for. The slug is fixed once the environment is created.
- **Image:** choose a valid sandbox image. The engine downloads an image the first time a sandbox uses it, so the first start takes longer. [A warm or private image](#download-an-image-ahead-of-its-first-use) is downloaded earlier.
- **Size:** choose Small, Medium or Large, or set CPU, memory and disk yourself. Medium is the platform default and Large the platform maximum. A sandbox cannot use more than its CPU and memory. The disk size limits the sandbox's own volume where the host supports it. See [Disk size](#disk-size).
- **Access:** add the hosts agents can reach from this environment, such as `api.github.com` or `*.internal.example.com`. **Add common package registries** adds npm, PyPI, the Go proxy, crates.io and Debian. Grant actions on [connections](register-connection.md) the same way as on an agent.

The effective access panel shows everything agents can reach with the environment.

### Disk size

The size limits the volume that holds a sandbox's home folder and temporary files. It does not limit the run's workspace, which the sandbox shares with the agent.

The container engine enforces it only when its data directory is on XFS or ext4 with project quotas turned on. On any other host the sandbox starts without a limit, and `docker compose logs agents` shows one warning that says so.

The default and maximum sizes are the [platform setting](white-labelling.md#change-the-name-without-a-file) `environment_sizes`, 2 CPU, 4Gi of memory and 10Gi of disk without one. `agents.environments.defaultSize` and `agents.environments.maxSize` in `config/cmd.keelgate-agents.yaml` of the bundle win over it. A smaller maximum leaves environments that exist as they are and refuses the next save of one that is over it.

To keep environments in files, declare an `Environment`. See [Declarative resources](declarative-resources.md#create-an-environment).

## Attach it to an agent

Attach environments when you [create an agent](create-an-agent.md), or from the agent's configuration page. The first environment you attach is the agent's default. **Make default** changes it. An agent with no environment runs on `keelgate-base` at the default size.

An agent can use the hosts and connections of every environment attached to it, whichever environment its sandbox runs in. At run time, the agent lists its environments with `list_environments`, starts a sandbox in one with `provision_sandbox`, and moves to another with `replace_environment`. Replacing an environment deletes the agent's sandbox and starts a new one in the other environment. Everything in the old sandbox is gone, including running commands, build caches and installed tools. The run's workspace is not part of the sandbox. Its files carry over.

An environment attached to an agent cannot be deleted. Detach it from every agent first.

Environments can also be managed through the API at `/api/v1/environments` and the `agents.environments.*` tools in the keelgate MCP server. Sandbox images are registered only as `SandboxImage` files.
