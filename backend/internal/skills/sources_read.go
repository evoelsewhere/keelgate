package skills

// Reading repositories and plugins into a preview. A repository is read as text
// first, which is enough to find what it offers, and then again with the
// content of only the folders that are wanted
// (docs/adr/2026-12-23-catalogs-skills-and-plugins.md, section 3).

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"golang.org/x/sync/semaphore"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/gitblob"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// textRules hold text only.
func (s *SourceService) textRules() source.Rules {
	return source.Rules{MaxFileBytes: s.limits.BytesPerFile, TextOnly: true, IsText: isTextPath}
}

// folderRules hold every file below the folders, of any type.
func (s *SourceService) folderRules(folders []string) source.Rules {
	return source.Rules{MaxFileBytes: s.limits.BytesPerFile, Keep: func(p string) bool {
		return slices.ContainsFunc(folders, func(f string) bool { return f == "" || p == f || strings.HasPrefix(p, f+"/") })
	}}
}

// tree reads the files below folder at commit sha.
func (s *SourceService) tree(ctx context.Context, token, owner, repo, sha, folder string, rules source.Rules) (source.Tree, error) {
	kept := int64(sourceKeptBytes)
	if s.limits.ArchiveBytes > 0 {
		kept = min(kept, s.limits.ArchiveBytes)
	}
	return s.archive(ctx, s.reads, kept, token, owner, repo, sha, folder, rules)
}

// archive is tree within slots, holding up to kept bytes of files.
func (s *SourceService) archive(ctx context.Context, slots *semaphore.Weighted, kept int64, token, owner, repo, sha, folder string, rules source.Rules) (source.Tree, error) {
	if err := slots.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	defer slots.Release(1)
	var out source.Tree
	err := s.repos.GetArchive(ctx, token, owner, repo, sha, func(r io.Reader) error {
		var err error
		out, err = source.ReadTarGz(r, folder, rules, source.TarLimits{
			Received: sourceReceivedBytes, Unpacked: sourceUnpackedBytes, Entries: sourceEntries, Kept: kept,
		})
		return err
	})
	if err != nil {
		return nil, repositoryError(err)
	}
	return out, nil
}

// pluginFolders are the folders that the plugin in folder of repo is built
// from: its own, and those its manifest takes from the repository.
func pluginFolders(repo source.Tree, folder string) []string {
	out := []string{folder}
	if man, ok := source.ReadManifest(repo.Sub(folder), ""); ok {
		out = append(out, source.ComposePaths(man)...)
	}
	return out
}

// pluginTree reads the repository below base with the content of the plugin in
// folder of it. A plugin that is composed from other folders takes a second read.
func (s *SourceService) pluginTree(ctx context.Context, token, owner, repo, sha, base, folder string) (source.Tree, error) {
	out, err := s.tree(ctx, token, owner, repo, sha, base, s.folderRules([]string{folder}))
	if err != nil {
		return nil, err
	}
	if folders := pluginFolders(out, folder); len(folders) > 1 {
		return s.tree(ctx, token, owner, repo, sha, base, s.folderRules(folders))
	}
	return out, nil
}

// readUnit reads the plugin of a catalog unit. held is the files below the
// source's folder at the draft's commit with the plugin's content, or nil to
// read them.
func (s *SourceService) readUnit(ctx context.Context, tenantID string, data draftData, u draftUnit, held source.Tree, blobs map[string][]byte) (draftUnit, error) {
	// The token reads the source's repository and no other, so a catalog
	// cannot reach another private repository of the integration.
	var token string
	if strings.EqualFold(u.Owner, data.Owner) && strings.EqualFold(u.Repo, data.Repo) {
		var err error
		if token, err = s.token(ctx, tenantID, data.Integration, u.Owner, u.Repo); err != nil {
			return u, err
		}
	}
	if u.Commit == "" {
		var err error
		if u.Commit, err = s.commitOf(ctx, token, u); err != nil {
			return u, err
		}
	}
	local := data.sameRepository(u)
	folder, base := u.Folder, ""
	if local {
		folder, base = u.Entry.Source.Path, data.Folder
	}
	if !local {
		held = nil
	}
	held, err := s.unitTree(ctx, tenantID, token, data, u, held, base, folder)
	if err != nil {
		return u, err
	}
	plugin := source.ReadPlugin(source.Compose(held, folder), u.Entry, data.Format, local && folder == "")
	skillBase := u.Name
	if local {
		skillBase = folder
	}
	u.Skills = s.draftSkills(plugin.Skills, func(f, _ string) string {
		if p := path.Join(skillBase, f); p != "" && p != "." {
			return p
		}
		return data.Repo
	}, blobs)
	u.Read, u.LeftOut, u.Warnings = true, plugin.LeftOut, nil
	if u.Description == "" {
		u.Description = plugin.Description
	}
	s.addPluginParts(&u, plugin, blobs)
	return u, s.compare(ctx, tenantID, data, &u)
}

// unitTree returns held when there is one, else the repository of u with the
// content of the plugin in folder of base.
func (s *SourceService) unitTree(ctx context.Context, tenantID, token string, data draftData, u draftUnit, held source.Tree, base, folder string) (source.Tree, error) {
	if held != nil {
		return held, nil
	}
	if data.sameRepository(u) {
		tree, ok, err := s.heldTree(ctx, tenantID, token, data)
		if err != nil || ok {
			return tree, err
		}
	}
	return s.pluginTree(ctx, token, u.Owner, u.Repo, u.Commit, base, folder)
}

// commitOf is the commit the reference of a unit names now.
func (s *SourceService) commitOf(ctx context.Context, token string, u draftUnit) (string, error) {
	refs, err := s.refs(ctx, token, u.Owner, u.Repo)
	if err != nil {
		return "", err
	}
	commit, ok := refs.Commit(u.Ref)
	if !ok {
		return "", fmt.Errorf("%w: %s/%s has no %q", ErrRepositoryNotFound, u.Owner, u.Repo, u.Ref)
	}
	return commit, nil
}

// addPluginParts adds the manifest, parts and files of a plugin to u. A plugin
// over a limit keeps its skills only, and cannot be taken whole.
func (s *SourceService) addPluginParts(u *draftUnit, p source.Plugin, blobs map[string][]byte) {
	u.Warnings = append(u.Warnings, p.Warnings...)
	var size int64
	for _, f := range p.Files {
		size += int64(len(f.Data))
	}
	switch {
	case over(len(p.Files), s.limits.FilesPerPlugin):
		u.OverLimit = fmt.Sprintf("The plugin has %d files, over filesPerPlugin (%d).", len(p.Files), s.limits.FilesPerPlugin)
	case over(size, s.limits.BytesPerPlugin):
		u.OverLimit = fmt.Sprintf("The plugin holds %d bytes, over bytesPerPlugin (%d).", size, s.limits.BytesPerPlugin)
	}
	if u.OverLimit != "" {
		u.Warnings = append(u.Warnings, u.OverLimit)
		return
	}
	info := draftPlugin{
		Title: p.Title, Version: p.Version, Format: string(p.Format), AuthorName: p.Author.Name, AuthorURL: p.Author.URL,
		License: p.License, Homepage: p.Homepage, Keywords: p.Keywords, ManifestPath: p.ManifestPath, Manifest: p.ManifestText,
		Readme: p.Readme, Components: p.Components, Omitted: p.Omitted, Dependencies: p.Dependencies,
	}
	info.Options = slices.Clone(p.Options)
	for i := range info.Options {
		if info.Options[i].Sensitive {
			info.Options[i].Default = ""
		}
	}
	if len(p.Network) > 0 {
		info.Network, _ = json.Marshal(p.Network) // strings only
	}
	for _, f := range p.Files {
		sha := gitblob.SHA(f.Data)
		blobs[sha] = f.Data
		info.Files = append(info.Files, manifestFile{
			SkillFileInfo: SkillFileInfo{Path: f.Path, Size: int64(len(f.Data)), Executable: f.Executable}, SHA: sha, Binary: f.Binary,
		})
	}
	u.draftPlugin = info
}

// repositoryUnit reads a repository without a catalog: one plugin when its
// root has a manifest, else every folder with a SKILL.md. found is its text.
// keep is the name the unit has in an existing source, "" for a new preview,
// which needs a skill or a part.
func (s *SourceService) repositoryUnit(ctx context.Context, tenantID, token string, data draftData, found source.Tree, blobs map[string][]byte, keep string) (draftUnit, error) {
	name := data.Repo
	if data.Folder != "" {
		name = path.Base(data.Folder)
	}
	u := draftUnit{Name: name, Owner: data.Owner, Repo: data.Repo, Folder: data.Folder, Ref: data.Ref, Commit: data.Commit, Read: true}
	man, isPlugin := source.ReadManifest(found, "")
	folders := []string{""}
	if !isPlugin {
		folders = nil
		for _, f := range source.FindSkills(found) {
			folders = append(folders, f.Folder)
		}
	}
	var tree source.Tree
	if len(folders) > 0 {
		var err error
		if tree, err = s.tree(ctx, token, data.Owner, data.Repo, data.Commit, data.Folder, s.folderRules(folders)); err != nil {
			return u, err
		}
	}
	var skills []source.SkillFolder
	var plugin source.Plugin
	if isPlugin {
		if man.Name != "" && !strings.ContainsAny(man.Name, "/\\?#%") {
			u.Name = man.Name
		}
		plugin = source.ReadPlugin(tree, source.Entry{Name: u.Name}, man.Format, true)
		u.Plugin, u.Description, u.LeftOut, skills = true, plugin.Description, plugin.LeftOut, plugin.Skills
	} else {
		skills = source.FindSkills(tree)
	}
	if keep != "" {
		u.Name = keep
	} else if len(skills) == 0 && len(plugin.Components) == 0 {
		return u, fmt.Errorf("%w: no skill and no plugin was found", ErrInvalidSource)
	}
	root := data.Repo
	u.Skills = s.draftSkills(skills, func(folder, _ string) string {
		if folder == "" {
			return root
		}
		return folder
	}, blobs)
	if isPlugin {
		s.addPluginParts(&u, plugin, blobs)
	}
	return u, s.compare(ctx, tenantID, data, &u)
}

// usableParts reports whether some harness uses one of the parts.
func usableParts(components []source.Component) bool {
	return slices.ContainsFunc(components, someHarnessUses)
}
