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

Push the image to a registry. keelgate does not build images.

### Add it in the console

Open **Environments**, choose **Sandbox images** and then **Add image**. You need `platform:sandbox-images:write`, which only `platform-admin` holds among the built-in roles, and a tenant whose `apiAuthoring` is not `Disabled`.

1. Enter the reference, such as `ghcr.io/example-org/sandbox-go:1.4.0`, and for a private registry turn on **The registry needs a sign-in** and enter a user name and a password or token. Choose **Check**.
2. keelgate reads the image from its registry. An image that fails a check is not saved:

   | Check | Answer |
   | --- | --- |
   | The image runs as `USER 100` or `100:<gid>`. A user name such as `keelgate` is rejected. | not usable |
   | The image carries the `io.keelgate.sandbox.base` label, which the base image sets | not usable |
   | The registry can be read with the credentials | the registry's error |

3. Name the image, describe it and choose **Add image**.

The image is pinned to its digest, and every sandbox runs that digest. **Check again** reads the tag once more and pins what it now points at. If the registry cannot be read then, the pinned digest stays in use.

The credentials are stored encrypted, are never shown again and are sent only to the registry they were entered for. **Edit** replaces or removes them. A change of the reference to another registry asks for them again. Because they are stored, keelgate downloads the image again when the host has lost it.

The registry has to be on a public `https` address. `KEELGATE_ENDPOINTS_ALLOW_PRIVATE=true` in `.env` also allows `http` and private addresses. Loopback, link-local and the addresses of keelgate's own networks stay refused.

The page shows whether the host holds the image and, after a failed download, why. An image that an environment uses cannot be deleted.

### Or declare it in a file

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

The checks are the same. An image that fails one is refused, and one whose registry cannot be read is pending, with the registry's error. A new push to the same tag takes effect at the next `keelgate apply`.

A name belongs to the console or to a file. The console shows an image of a file and cannot change it, and `keelgate apply` neither changes nor removes an image of the console. It refuses a file with the name of one.

The names of the four built-in images are taken. The environment form lists the tenant's images and says why an invalid one cannot be used.

#### Private registries of a declared image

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

`keelgate apply` checks the image with the credentials, and the engine then downloads it in the background. A sandbox that starts before the download ends waits for it. keelgate does not store the credentials of a file. If you delete the image from the host, run `keelgate apply` again to download it.

`docker compose logs agents` shows a download that fails.

### Download an image ahead of its first use

The engine downloads a public image when the first sandbox needs it. Turn on **Keep it on the host** in the console, or set `spec.warm: true` in the file, to have it downloaded when it is saved or applied, so that the first start is as quick as the next.

keelgate also downloads the warm images the host is missing each time the `agents` service starts, one after the other. A private image of a file comes back only with the next `keelgate apply`, because its credentials are not stored.

**Sandbox images** shows an image as **On the host** when the host holds it, however it got there, and the environment form marks it **Warm**.

## Create the environment

Open **Environments** and choose **New environment**. The form has these steps:

1. **Start:** pick a template, copy an existing environment or start blank. A template fills in the image, the software and the size. **Go straight to Review** skips the steps you do not want to change.
2. **Image:** choose a valid sandbox image. The engine downloads an image the first time a sandbox uses it, so the first start takes longer. [A warm or private image](#download-an-image-ahead-of-its-first-use) is downloaded earlier.
3. **Software:** tick what every sandbox starts with. See [Software](#software).
4. **Size:** choose a preset, or set CPU, memory and disk yourself. See [Sizes](#sizes).
5. **Access:** add the hosts agents can reach from this environment, such as `api.github.com` or `*.internal.example.com`. **Add common package registries** adds npm, PyPI, the Go proxy, crates.io and Debian. Grant actions on [connections](register-connection.md) the same way as on an agent.
6. **Setup:** add a setup script and plain variables. See [Setup](#setup).
7. **Review:** name the environment and check what it holds and opens. Agents read the description when they choose an environment, so mention the repositories or tasks it is for. The slug is fixed once the environment is created.

The effective access panel shows everything agents can reach with the environment.

### Software

The list is grouped, for example into databases, queues, browsers and languages. Open a group or search. Each entry says what it is, how much memory it adds, how much it downloads on first use and what comes with it, such as `psql` with PostgreSQL.

A service such as PostgreSQL runs beside the sandbox and answers on `localhost`. A tool such as Node.js is added to the sandbox. [Sandboxes](../concepts/sandboxes.md#software) explains both.

Two services that need the same port or set the same variable cannot be chosen together. The form says which. An entry can also be turned off, or wait for an administrator to accept its terms. Both are set in **Platform settings**.

Beside the list you see what is chosen, the memory it adds and what the agent is told. Before you save, the text is a preview without the values of variables.

A version that keelgate no longer offers runs as the default version. The list and the form say so, and **Update** opens the environment so you can save the new version.

### Sizes

The presets are Small (1 CPU, 2 GB, 5 GB disk), Medium (2 CPU, 4 GB, 10 GB), Large (4 CPU, 8 GB, 20 GB) and X-Large (8 CPU, 16 GB, 40 GB). Medium is the default. A preset that does not fit cannot be chosen.

The largest size follows the server unless an administrator sets a lower one: all CPUs the container engine has, the [memory for agents](deployment.md#size-the-host) less the 1 GB of the agent itself, and 40 GB of disk. `GET /api/v1/environment-sizes` shows the figures, what is free now and how many sandboxes of each preset fit at the same time.

The default and maximum sizes are the [platform setting](white-labelling.md#change-it-in-the-console) `environment_sizes`. A dimension of the maximum left empty is automatic, and one above what the server has is cut to it. `agents.environments.defaultSize` and `agents.environments.maxSize` in `config/cmd.keelgate-agents.yaml` of the bundle win over the setting. A smaller maximum leaves environments that exist as they are and refuses the next save of one that is over it. A run whose environment the server can no longer hold fails and says why.

The memory of the services comes on top of the size. Each service has its own limit, which you can raise in the Size step. The step shows the figures of the server, why a preset does not fit and how many runs fit at once.

After five runs in 30 days, the Size step and the view say how much memory the runs used at most, against the size. They name a service that ran out of memory. When another preset fits better, they say why, and **Apply** selects it. Nothing changes until you save.

### Disk size

The size limits the volume that holds a sandbox's home folder and temporary files. It does not limit the run's workspace, which the sandbox shares with the agent.

The container engine enforces it only when its data directory is on XFS or ext4 with project quotas turned on. On any other host the sandbox starts without a limit, and `docker compose logs agents` shows one warning that says so.

### Setup

The setup script runs once, before the first command of the agent, with the software and access of the environment. It has 10 minutes. The home folder is kept for the agent, so the next run starts from it. A script that fails does not stop the run.

**View** on an environment shows **Setup results**: for each agent, whether the script worked, how long it took, the size that is kept and until when it is used. The end of the output of a failed script is shown on demand. The output of an agent that acts for a person is not shown here, nor that of an agent whose runs you may not see. **Clear results** deletes what is kept, so the script runs again on the next run. The run page says on its timeline what each sandbox got.

Variables are plain settings, such as a log level. Anyone who can read the environment sees them, so do not put secrets there. Add a key or a password as a [connection](register-connection.md). A variable that the platform or the software sets is refused.

To keep environments in files, declare an `Environment`. See [Declarative resources](declarative-resources.md#create-an-environment).

## Attach it to an agent

Attach environments when you [create an agent](create-an-agent.md), or from the agent's configuration page. The first environment you attach is the agent's default. **Make default** changes it. An agent with no environment runs on `keelgate-base` at the default size.

An agent can use the hosts and connections of every environment attached to it, whichever environment its sandbox runs in. At run time, the agent lists its environments with `list_environments`, starts a sandbox in one with `provision_sandbox`, and moves to another with `replace_environment`. Replacing an environment deletes the agent's sandbox and starts a new one in the other environment. Everything in the old sandbox is gone, including running commands, build caches and installed tools. The run's workspace is not part of the sandbox. Its files carry over.

An environment attached to an agent cannot be deleted. Detach it from every agent first.

Environments can also be managed through the API at `/api/v1/environments` and the `agents.environments.*` tools in the keelgate MCP server, software, variables and the setup script included. A replace clears what it leaves out. Sandbox images are written at `/api/v1/sandbox-images`.

## Fill in an environment from a repository

**Suggest from a repository** reads the files of a project and suggests an image, software and a size. Each suggestion says why and which file it comes from. Untick what you do not want, then apply the rest. Nothing is saved until you save the environment.

- **A connected repository:** choose a GitHub connection, then one of its repositories. You see the repositories you may read through that connection: you need its `contents:read` scope for them.
- **A public repository:** type `owner/name`.
- **Files:** drop files such as `compose.yaml`, `package.json` or `go.mod` from your computer.

A branch and a folder are optional. keelgate reads the root folder and that folder only, and only files that say what a project needs. It runs nothing and keeps nothing. A service in `compose.yaml` that the catalogue does not have is named, so that you can add it under [Your services](#add-a-service-of-your-own).

## Add a service of your own

**Environments > Sandbox images > Your services** adds a server the catalogue does not have. It needs the `platform:sandbox-images:write` scope. Give the image with a version tag, the port, the user as `uid:gid`, the memory, and how an agent uses it. **Check** reads the image from its registry. The image is pinned to its digest, and registry credentials are stored encrypted.

Environments name the service as `custom/<name>`. It runs beside each sandbox like a catalogue service:

- It must listen on `127.0.0.1` only. When it also listens on another address, on any port, keelgate refuses it, because other containers could reach it. The sandbox still starts, and the agent is told why the service is missing. Most servers have a setting for this, such as `--bind-address=127.0.0.1`.
- It is ready when its port answers on `localhost` within its start time.
- It never runs as root. Its file system is read-only except for the writable folders and temporary folders you name.
- A variable is not a secret. `{{password}}` in a value is replaced by a password made up for each sandbox.

A service that an environment names cannot be deleted.
