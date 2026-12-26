package keelgatemcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerEnvironmentTools wires the sandbox environment tools. The agents service enforces
// agents:environments:read and :write and recompiles the grants of attached agents.
func registerEnvironmentTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client, product string) {
	base := b.Agents + "/api/v1/environments"

	addTool(srv, "agents.environments.list",
		"List the sandbox environments in the caller's tenant. Use the ids in environments for agents.create and agents.update.",
		func(ctx context.Context, a listArgs) (*sdk.CallToolResult, error) {
			return listResult(a, "environments")(jc.Get(ctx, caller(ctx), base, "", nil))
		})

	addTool(srv, "agents.environments.get",
		"Get a single environment by id: its sandbox image, size, software, variables, setup script, egress hosts and connectors.",
		func(ctx context.Context, a environmentIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/{id}", nil, a.ID))
		})

	addTool(srv, "agents.environments.create",
		"Create a sandbox environment: a sandbox image, a size, software such as a database or a language, and the egress "+
			"hosts and credential connections of the agents it is attached to. Call agents.sandbox_images.list for image "+
			"names, agents.environments.software for software names and agents.connectors for connection names and actions. "+
			"agents.environments.suggest reads a repository and says what it needs.",
		func(ctx context.Context, a environmentArgs) (*sdk.CallToolResult, error) {
			if a.Name == "" {
				return toolError(errors.New("name is required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), base, "", a))
		})

	addTool(srv, "agents.environments.replace",
		"Replace an environment in full. Every field you omit is cleared except the slug, also software, variables and the "+
			"setup script, and an omitted size dimension takes the default. Fetch it first with agents.environments.get. Edits apply to every agent it is attached to.",
		func(ctx context.Context, a replaceEnvironmentArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Put(ctx, caller(ctx), base, "/{id}", a.environmentArgs, a.ID))
		})

	addTool(srv, "agents.environments.delete",
		"Delete an environment by id. Fails while any agent type has it attached.",
		func(ctx context.Context, a environmentIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Delete(ctx, caller(ctx), base, "/{id}", nil, a.ID))
		})

	addTool(srv, "agents.environments.sizes",
		"Get the default and maximum environment sizes (CPU, memory and local disk). An environment cannot ask for more than the maximum.",
		func(ctx context.Context, _ noArgs) (*sdk.CallToolResult, error) {
			return jsonResult(jc.Get(ctx, caller(ctx), b.Agents, "/api/v1/environment-sizes", nil))
		})

	addTool(srv, "agents.capacity",
		"Read the memory that agents may hold on the host, what is reserved and what is free, which agents hold it and how "+
			"many containers there are. What other work on the host holds is one sum, other_bytes. The figures are the limits "+
			"of containers, not what they use, and were read at read_at. known is false before the first read.",
		func(ctx context.Context, _ noArgs) (*sdk.CallToolResult, error) {
			return jsonResult(jc.Get(ctx, caller(ctx), b.Agents, "/api/v1/runtime-capacity", nil))
		})

	addTool(srv, "agents.environments.software",
		"List the software an environment may name: services such as databases, which run beside the sandbox, and tools on "+
			"its PATH. Each has a name, kind, versions and the memory a service takes. Pass name for one entry in full: the "+
			"variables it sets, its commands and how an agent uses it.",
		func(ctx context.Context, a softwareArgs) (*sdk.CallToolResult, error) {
			body, err := jc.Get(ctx, caller(ctx), b.Agents, "/api/v1/environment-software", nil)
			if err != nil {
				return jsonResult(nil, err)
			}
			return jsonResult(shapeSoftware(body, a.Name))
		})

	addTool(srv, "agents.environments.suggest",
		"Read a GitHub repository and suggest the sandbox image, software and size its project needs, each with the reason "+
			"and the file it comes from. Nothing is saved.",
		func(ctx context.Context, a suggestArgs) (*sdk.CallToolResult, error) {
			if a.Repository == "" {
				return toolError(errors.New("repository is required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), b.Agents, "/api/v1/environment-suggestions", a))
		})

	addTool(srv, "agents.environments.setup",
		"Get the last results of an environment's setup script, one for each agent that ran it.",
		func(ctx context.Context, a environmentIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/{id}/setup", nil, a.ID))
		})

	forward(srv, "agents.environments.clear_setup",
		"Forget the home folders an environment's setup script prepared, so the script runs again for each agent's next run.",
		func(ctx context.Context, a environmentIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), base, "/{id}/setup", nil, a.ID)
		})

	forward(srv, "agents.environments.suggest_repositories",
		"List the repositories a GitHub connection can read, for agents.environments.suggest.",
		func(ctx context.Context, a suggestRepositoriesArgs) (json.RawMessage, error) {
			if err := given("connection", a.Connection); err != nil {
				return nil, err
			}
			q := newQuery().str("connection", a.Connection).values()
			return jc.Get(ctx, caller(ctx), b.Agents, "/api/v1/environment-suggestions/repositories", q)
		})

	addTool(srv, "agents.sandbox_images.list",
		"List the sandbox images registered in the caller's tenant, with whether each is valid and why not. "+
			"An environment names one by name; "+si.BaseName+" is the "+product+" base image.",
		func(ctx context.Context, _ noArgs) (*sdk.CallToolResult, error) {
			return jsonResult(jc.Get(ctx, caller(ctx), b.Agents, "/api/v1/sandbox-images", nil))
		})
}

// softwareListFields are the fields agents.environments.software returns for every entry. The whole catalog is larger
// than one response may be.
var softwareListFields = []string{"name", "label", "group", "kind", "enabled", "default_version", "versions", "memory_bytes"}

// shapeSoftware makes the catalog fit a response: the entry called name in full, or a short line for each.
func shapeSoftware(body json.RawMessage, name string) (json.RawMessage, error) {
	var catalog struct {
		Software  []map[string]json.RawMessage `json:"software"`
		Templates json.RawMessage              `json:"templates"`
	}
	if err := json.Unmarshal(body, &catalog); err != nil {
		return nil, fmt.Errorf("decode software catalog: %w", err)
	}
	short := make([]map[string]any, 0, len(catalog.Software))
	for _, entry := range catalog.Software {
		if name != "" {
			var n string
			if json.Unmarshal(entry["name"], &n) == nil && n == name {
				return json.Marshal(entry)
			}
			continue
		}
		line := map[string]any{}
		for _, f := range softwareListFields {
			line[f] = entry[f]
		}
		var versions []struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(entry["versions"], &versions); err != nil {
			return nil, fmt.Errorf("decode software versions: %w", err)
		}
		names := make([]string, len(versions))
		for i, v := range versions {
			names[i] = v.Version
		}
		line["versions"] = names
		short = append(short, line)
	}
	if name != "" {
		return nil, fmt.Errorf("the catalog has no software %q", name)
	}
	return json.Marshal(map[string]any{"software": short, "templates": catalog.Templates})
}

// ── tool argument types ───────────────────────────────────────────────────────

type environmentIDArgs struct {
	ID string `json:"id" jsonschema:"the environment id"`
}

type environmentArgs struct {
	Slug         string         `json:"slug,omitempty" jsonschema:"what agents select the environment by: lowercase letters, digits and hyphens, unique within the tenant; derived from name when omitted on create, and it cannot change"`
	Name         string         `json:"name" jsonschema:"the environment's name for people"`
	Description  string         `json:"description,omitempty" jsonschema:"what this environment is for; agents read it when they choose one"`
	SandboxImage string         `json:"sandbox_image,omitempty" jsonschema:"name of a valid sandbox image from agents.sandbox_images.list; omit for the base image, keelgate-base"`
	Size         *sizeArg       `json:"size,omitempty" jsonschema:"CPU, memory and local disk; omitted values take the install default"`
	EgressHosts  []string       `json:"egress_hosts,omitempty" jsonschema:"hosts agents in this environment may reach (e.g. api.github.com)"`
	Connectors   []connectorArg `json:"connectors,omitempty" jsonschema:"credential connections and the actions allowed; call agents.connectors to list"`
	Software     []softwareArg  `json:"software,omitempty" jsonschema:"databases, languages and other software of the sandbox; call agents.environments.software to list"`
	Variables    []variableArg  `json:"variables,omitempty" jsonschema:"plain settings of the sandbox such as a log level. Never a secret: everyone who reads the environment sees them. A credential belongs to a connection"`
	SetupScript  string         `json:"setup_script,omitempty" jsonschema:"shell script that prepares the home folder before an agent's first command; the folder is kept for the agent's next runs"`
}

type softwareArg struct {
	Name    string `json:"name" jsonschema:"the entry's name (e.g. postgresql)"`
	Version string `json:"version,omitempty" jsonschema:"one of the entry's versions; omit for the default"`
	Memory  string `json:"memory,omitempty" jsonschema:"memory limit of a service as a quantity (e.g. 1Gi); omit for the default"`
}

type variableArg struct {
	Name  string `json:"name" jsonschema:"the variable's name"`
	Value string `json:"value" jsonschema:"the variable's value"`
}

type softwareArgs struct {
	Name string `json:"name,omitempty" jsonschema:"return this entry in full"`
}

type suggestRepositoriesArgs struct {
	Connection string `json:"connection" jsonschema:"the GitHub connection, from agents.connectors"`
}

type suggestArgs struct {
	Repository string `json:"repository" jsonschema:"owner/name, or the address on github.com"`
	Branch     string `json:"branch,omitempty" jsonschema:"a branch or a tag; omit for the default branch"`
	Folder     string `json:"folder,omitempty" jsonschema:"a folder to read besides the root"`
	Connection string `json:"connection,omitempty" jsonschema:"the GitHub connection a private repository is read through"`
}

type sizeArg struct {
	CPU    string `json:"cpu,omitempty" jsonschema:"CPU limit as a quantity (e.g. 2 or 500m)"`
	Memory string `json:"memory,omitempty" jsonschema:"memory limit as a quantity (e.g. 4Gi)"`
	Disk   string `json:"disk,omitempty" jsonschema:"local disk for HOME, TMPDIR, build caches, tool installs and the working folder, if any (e.g. 10Gi)"`
}

type replaceEnvironmentArgs struct {
	ID string `json:"id" jsonschema:"the environment id to replace"`
	environmentArgs
}
