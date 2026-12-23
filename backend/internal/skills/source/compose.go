package source

import (
	"maps"
	"path"
	"slices"
	"strings"
)

// github/awesome-copilot keeps a plugin's content at the root of the
// repository and lists it under its own key; its build copies the files into
// the plugin. Compose does what that build does.
const compositionKey = "com.github.awesome-copilot"

// composedTargets are the folders of a built plugin, by the key that lists them.
var composedTargets = map[string]string{
	"skills":     "skills",
	"agents":     copilotDir + "/agents",
	"commands":   copilotDir + "/commands",
	"hooks":      copilotDir + "/hooks",
	"extensions": copilotDir + "/extensions",
}

// maxComposed bounds the paths one plugin may list.
const maxComposed = 500

func composition(doc map[string]any) map[string][]string {
	extensions, _ := doc["extensions"].(map[string]any)
	listed, _ := extensions[compositionKey].(map[string]any)
	out := map[string][]string{}
	for key := range composedTargets {
		for _, p := range textList(listed[key]) {
			// A path that leaves the repository is refused.
			clean, ok := CleanPath(strings.TrimPrefix(p, "./"))
			if ok && clean != "" && len(out[key]) < maxComposed {
				out[key] = append(out[key], clean)
			}
		}
	}
	return out
}

// sourceNames are the files of the repository that a listed path can stand
// for: the build reads agents/x.agent.md for ./agents/x.md.
func sourceNames(key, p string) []string {
	if stem, ok := strings.CutSuffix(p, ".md"); key == "agents" && ok && !strings.HasSuffix(stem, ".agent") {
		return []string{p, stem + ".agent.md"}
	}
	return []string{p}
}

// ComposePaths returns the files and folders of the repository, outside the
// plugin's own folder, that the plugin of the manifest is built from.
func ComposePaths(man Manifest) []string {
	var out []string
	for key, listed := range man.composed {
		for _, p := range listed {
			out = append(out, sourceNames(key, p)...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Compose returns the tree of the plugin in folder of repo, with the files its
// manifest takes from elsewhere in the repository. A file the folder already
// holds wins.
func Compose(repo Tree, folder string) Tree {
	plugin := repo.Sub(folder)
	man, ok := ReadManifest(plugin, "")
	if !ok || len(man.composed) == 0 {
		return plugin
	}
	out := maps.Clone(plugin)
	add := func(p string, f File) {
		if _, taken := out[p]; !taken {
			out[p] = f
		}
	}
	for key, listed := range man.composed {
		target := composedTargets[key]
		for _, p := range listed {
			for _, name := range sourceNames(key, p) {
				if f, isFile := repo[name]; isFile {
					add(path.Join(target, path.Base(name)), f)
					break
				}
			}
			for rel, f := range repo.Sub(p) {
				add(path.Join(target, path.Base(p), rel), f)
			}
		}
	}
	return out
}
