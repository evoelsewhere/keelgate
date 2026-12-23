package agents

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

// workspaceFile starts the id of a file of the run's workspace. Its rest is the path inside the workspace.
const workspaceFile = "workspace:"

// fileMentions are the files of a run's workspace. Uploaded files are not served yet.
type fileMentions struct {
	runs  *RunService
	files runFileSearcher
}

func (m *fileMentions) resolve(ctx context.Context, q *mentionQuery, id string) (taggedThing, error) {
	rel, ok := strings.CutPrefix(id, workspaceFile)
	if !ok {
		return taggedThing{unavailable: "Uploaded files are not supported yet"}, nil
	}
	if q.run == nil || m.files == nil || !fs.ValidPath(rel) || rel == "." || oneLine(rel) != rel {
		return taggedThing{}, errMentionNotFound
	}
	target, err := m.runs.instanceTarget(ctx, q.run.InstanceID)
	if err != nil {
		return taggedThing{}, err
	}
	found, err := m.files.HasFile(ctx, target, q.run.ID, rel)
	if err != nil && !errors.Is(err, sessionmanager.ErrSessionNotFound) {
		return taggedThing{}, err
	}
	if !found {
		return taggedThing{}, errMentionNotFound
	}
	return taggedThing{path: path.Join(runWorkspaceDir(q.run.ID), rel)}, nil
}

func (m *fileMentions) list(ctx context.Context, q *mentionQuery, text string) ([]Mentionable, string, error) {
	if q.run == nil || m.files == nil || q.run.InstanceID == "" {
		return nil, "", nil
	}
	target, err := m.runs.instanceTarget(ctx, q.run.InstanceID)
	if err != nil {
		return nil, "", err
	}
	found, err := m.files.SearchFiles(ctx, target, q.run.ID, text)
	// A run whose session has closed has no workspace to search.
	if errors.Is(err, sessionmanager.ErrSessionNotFound) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	out := make([]Mentionable, 0, len(found.Files))
	for _, f := range found.Files {
		out = append(out, Mentionable{Kind: MentionFile, ID: workspaceFile + f, Label: sessionmanager.CleanField(path.Base(f)), Detail: f})
	}
	var notice string
	if found.Truncated {
		notice = "Not every file was searched"
	}
	return out, notice, nil
}
