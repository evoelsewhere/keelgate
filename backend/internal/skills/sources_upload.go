package skills

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// Upload is the files of one upload: a ZIP file, or the files of a folder.
type Upload struct {
	Archive []byte
	Files   []source.UploadedFile
}

// uploadUnit is the unit of uploaded skills that belong to no plugin.
const uploadUnit = "skills"

// CreateUpload starts a preview from uploaded files.
func (s *SourceService) CreateUpload(ctx context.Context, tenantID string, actor Actor, upload Upload) (DraftView, error) {
	if err := s.writable(tenantID); err != nil {
		return DraftView{}, err
	}
	if _, declared := s.declared.Find(tenantID, UploadsSlug); declared {
		return DraftView{}, fmt.Errorf("%w: a declared Marketplace has the slug %q", ErrSourceConflict, UploadsSlug)
	}
	var tree source.Tree
	var err error
	if upload.Archive != nil {
		tree, err = source.ReadZip(upload.Archive, s.rules(), source.DefaultUploadLimits)
	} else {
		tree, err = source.ReadFiles(upload.Files, s.rules(), source.DefaultUploadLimits)
	}
	if err != nil {
		return DraftView{}, err
	}
	data := draftData{Kind: kindUpload, Slug: UploadsSlug, Name: "Uploads", Origin: originInternal}
	state, err := s.store.GetSource(ctx, tenantID, UploadsSlug)
	switch {
	case errors.Is(err, ErrSourceNotFound):
	case err != nil:
		return DraftView{}, err
	default:
		data.SourceVersion, data.Origin = state.Version, state.Origin
	}

	unit := draftUnit{Name: uploadUnit, Read: true}
	var folders []source.SkillFolder
	var plugin source.Plugin
	root := pluginRoot(tree)
	blobs := map[string][]byte{}
	if man, ok := source.ReadManifest(tree.Sub(root), ""); ok {
		if man.Name != "" && !strings.ContainsAny(man.Name, "/\\?#%") {
			unit.Name = man.Name
		}
		if unit.Name == uploadUnit {
			// The name of the loose uploaded skills stays theirs.
			unit.Name += "-plugin"
		}
		plugin = source.ReadPlugin(tree.Sub(root), source.Entry{Name: unit.Name}, man.Format, true)
		unit.Plugin, unit.Description, unit.LeftOut, folders = true, plugin.Description, plugin.LeftOut, plugin.Skills
	} else {
		folders = source.FindSkills(tree)
	}
	if len(folders) == 0 && len(plugin.Components) == 0 {
		return DraftView{}, fmt.Errorf("%w: no skill and no plugin was found", ErrInvalidSource)
	}
	unit.Skills = s.draftSkills(folders, func(_, name string) string { return name }, blobs)
	if unit.Plugin {
		s.addPluginParts(&unit, plugin, blobs)
	}
	if err := s.compare(ctx, tenantID, data, &unit); err != nil {
		return DraftView{}, err
	}
	data.Units = []draftUnit{unit}
	return s.insertDraft(ctx, tenantID, actor, data, blobs)
}

// pluginRoot is the single top folder of an upload that holds everything, else "".
func pluginRoot(t source.Tree) string {
	if _, ok := source.ReadManifest(t, ""); ok {
		return ""
	}
	var top string
	for p := range t {
		first, _, nested := strings.Cut(p, "/")
		if !nested || (top != "" && first != top) {
			return ""
		}
		top = first
	}
	return top
}
