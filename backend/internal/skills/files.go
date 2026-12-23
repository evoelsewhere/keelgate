package skills

// What a file is, and how the API answers with it.

import (
	"encoding/base64"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

// The types of a file.
const (
	fileText   = "text"
	fileImage  = "image"
	fileBinary = "binary"
)

const (
	// maxShownText and maxShownImage bound what the API sends to be shown.
	// Larger files are read by downloading the skill.
	maxShownText  = 1 << 20
	maxShownImage = 2 << 20
)

var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".svg": "image/svg+xml", ".avif": "image/avif", ".ico": "image/x-icon",
}

// scriptExtensions mark the files an agent may run.
var scriptExtensions = map[string]bool{
	".sh": true, ".bash": true, ".zsh": true, ".ps1": true, ".py": true, ".js": true, ".mjs": true, ".cjs": true,
	".ts": true, ".rb": true, ".pl": true, ".php": true, ".lua": true,
}

// isBinary reports content that is not text.
func isBinary(data []byte) bool { return !utf8.Valid(data) || slices.Contains(data, 0) }

// fileType is what the file at p is shown as. A text under the name of a
// picture is shown as text, since a command may run it. An SVG is both.
func fileType(p string, binary bool) string {
	ext := strings.ToLower(path.Ext(p))
	switch {
	case imageTypes[ext] != "" && (binary || ext == ".svg"):
		return fileImage
	case binary:
		return fileBinary
	}
	return fileText
}

func isScript(f manifestFile) bool {
	return f.Executable || scriptExtensions[strings.ToLower(path.Ext(f.Path))]
}

// fileInfo is f as the API lists it, with what is derived from it.
func fileInfo(f manifestFile) SkillFileInfo {
	out := f.SkillFileInfo
	out.Script, out.Type = isScript(f), fileType(f.Path, f.Binary)
	return out
}

func fileInfos(files []manifestFile) []SkillFileInfo {
	out := make([]SkillFileInfo, 0, len(files))
	for _, f := range files {
		out = append(out, fileInfo(f))
	}
	return out
}

// fileContent answers one file. A file too large to show, and a binary one,
// comes without content.
func fileContent(f manifestFile, read func() (string, error)) (SkillFileContent, error) {
	out := SkillFileContent{Path: f.Path, Size: f.Size, Type: fileType(f.Path, f.Binary), MediaType: imageTypes[strings.ToLower(path.Ext(f.Path))]}
	switch {
	case out.Type == fileImage && f.Size > maxShownImage, out.Type == fileText && f.Size > maxShownText:
		out.TooLarge = true
		return out, nil
	case out.Type == fileBinary:
		return out, nil
	}
	content, err := read()
	if err != nil {
		return SkillFileContent{}, err
	}
	switch {
	case out.Type == fileImage:
		out.Content, out.Encoding = base64.StdEncoding.EncodeToString([]byte(content)), "base64"
	case isBinary([]byte(content)):
		// A file stored before it was sniffed.
		out.Type = fileBinary
	default:
		out.Content = content
	}
	return out, nil
}
