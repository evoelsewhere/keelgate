package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerSandboxCatalogTools wires the writes of the tenant's sandbox images and its own services. A registry that needs
// a sign-in is set up in the console, since no tool takes a credential.
func registerSandboxCatalogTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	images := b.Agents + "/api/v1/sandbox-images"
	services := b.Agents + "/api/v1/sandbox-services"

	forward(srv, "agents.sandbox_images.create",
		"Add a sandbox image from a registry that needs no sign-in. It has to be made for a sandbox, such as one built on a "+
			"bundled image. The image is checked and pinned to its digest.",
		func(ctx context.Context, a createImageArgs) (json.RawMessage, error) {
			return jc.Post(ctx, caller(ctx), images, "", a)
		})

	forward(srv, "agents.sandbox_images.update",
		"Change a sandbox image added in the console. Only the fields you supply change, and its registry sign-in stays.",
		func(ctx context.Context, a updateImageArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Patch(ctx, caller(ctx), images, "/{name}", a.imageChange, a.Name)
		})

	forward(srv, "agents.sandbox_images.check",
		"Read a saved image's tag again and pin its new digest, or with image alone check a reference without saving it.",
		func(ctx context.Context, a checkImageArgs) (json.RawMessage, error) {
			if a.Name != "" {
				return jc.Post(ctx, caller(ctx), images, "/{name}/check", nil, a.Name)
			}
			if err := given("name or image", a.Image); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), images, "/check", map[string]string{"image": a.Image})
		})

	forward(srv, "agents.sandbox_images.delete",
		"Delete a sandbox image added in the console. Refused while an environment uses it.",
		func(ctx context.Context, a itemNameArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), images, "/{name}", nil, a.Name)
		})

	forward(srv, "agents.sandbox_services.list",
		"List the tenant's own services, which an environment names as custom/<name>, with the environments that use each.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), services, "", nil)
		})

	forward(srv, "agents.sandbox_services.create",
		"Add a service of the tenant from an image that needs no registry sign-in. The image is checked and pinned. Set only "+
			"what the image needs: port, and user, command, env, volumes or tmpfs when its defaults do not fit.",
		func(ctx context.Context, a createServiceArgs) (json.RawMessage, error) {
			return jc.Post(ctx, caller(ctx), services, "", a)
		})

	forward(srv, "agents.sandbox_services.update",
		"Change a service of the tenant. Only the fields you supply change, and its registry sign-in stays.",
		func(ctx context.Context, a updateServiceArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Patch(ctx, caller(ctx), services, "/{name}", a.serviceChange, a.Name)
		})

	forward(srv, "agents.sandbox_services.check",
		"Read a saved service's image tag again and pin its new digest.",
		func(ctx context.Context, a itemNameArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), services, "/{name}/check", nil, a.Name)
		})

	forward(srv, "agents.sandbox_services.delete",
		"Delete a service of the tenant. Refused while an environment uses it.",
		func(ctx context.Context, a itemNameArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), services, "/{name}", nil, a.Name)
		})
}

// ── tool argument types ───────────────────────────────────────────────────────

type createImageArgs struct {
	Name        string `json:"name" jsonschema:"the name environments use: lowercase letters, digits and hyphens"`
	Image       string `json:"image" jsonschema:"the image reference (e.g. ghcr.io/acme/sandbox:1)"`
	Description string `json:"description,omitempty" jsonschema:"what the image is for"`
	Warm        bool   `json:"warm,omitempty" jsonschema:"keep the image downloaded on the server"`
}

type updateImageArgs struct {
	Name string `json:"name" jsonschema:"the image to change"`
	imageChange
}

type imageChange struct {
	Version     int64   `json:"version" jsonschema:"the image's version, from agents.sandbox_images.list"`
	Image       *string `json:"image,omitempty" jsonschema:"new image reference"`
	Description *string `json:"description,omitempty" jsonschema:"new description"`
	Warm        *bool   `json:"warm,omitempty" jsonschema:"whether to keep the image downloaded on the server"`
}

type checkImageArgs struct {
	Name  string `json:"name,omitempty" jsonschema:"a saved image"`
	Image string `json:"image,omitempty" jsonschema:"an image reference that is not saved"`
}

type createServiceArgs struct {
	Name string `json:"name" jsonschema:"at most 40 lowercase letters, digits and hyphens"`
	serviceFields
}

type updateServiceArgs struct {
	Name string `json:"name" jsonschema:"the service to change"`
	serviceChange
}

type serviceChange struct {
	Version int64 `json:"version" jsonschema:"the service's version, from agents.sandbox_services.list"`
	serviceFields
}

type serviceFields struct {
	Image        *string            `json:"image,omitempty" jsonschema:"the image reference; required for a new service"`
	Description  *string            `json:"description,omitempty" jsonschema:"what the service is"`
	Usage        *string            `json:"usage,omitempty" jsonschema:"what an agent is told about using it, at most 300 characters; required for a new service"`
	Port         *int               `json:"port,omitempty" jsonschema:"the port it listens on at 127.0.0.1; required for a new service"`
	AlsoPorts    *[]int             `json:"also_ports,omitempty" jsonschema:"other ports it listens on"`
	User         *string            `json:"user,omitempty" jsonschema:"the user it runs as, as uid:gid; needed when the image names none or root"`
	Command      *[]string          `json:"command,omitempty" jsonschema:"the command instead of the image's"`
	Env          *map[string]string `json:"env,omitempty" jsonschema:"variables of the service; never a secret, {{password}} stands for a random one"`
	Variables    *map[string]string `json:"variables,omitempty" jsonschema:"variables set in the sandbox, such as its address"`
	Volumes      *[]string          `json:"volumes,omitempty" jsonschema:"folders with data"`
	Tmpfs        *[]string          `json:"tmpfs,omitempty" jsonschema:"folders kept in memory"`
	Memory       *string            `json:"memory,omitempty" jsonschema:"memory limit (default 512Mi)"`
	StartSeconds *int               `json:"start_seconds,omitempty" jsonschema:"how long it may take to start (default 60)"`
}
