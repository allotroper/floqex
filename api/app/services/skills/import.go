package skills

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"gopkg.in/yaml.v3"
)

const MaxImportBytes = 512 << 10
const maxMarkdown = maxBody + 4096

var ErrUnsupportedMetadata = fmt.Errorf("%w: unsupported skill metadata or dependencies", ErrInvalid)

// Import never extracts to disk, follows links, fetches dependencies or
// interprets tool declarations. Only the approved text files enter a draft.
func (l Library) Import(scope, filename string, data []byte) (Skill, error) {
	if len(data) == 0 || len(data) > MaxImportBytes {
		return Skill{}, ErrInvalid
	}
	var markdown string
	var files map[string]string
	switch {
	case strings.EqualFold(filename, "SKILL.md"):
		markdown = string(data)
	case strings.EqualFold(path.Ext(filename), ".zip"):
		var err error
		markdown, files, err = unpack(data)
		if err != nil {
			return Skill{}, err
		}
	default:
		return Skill{}, ErrInvalid
	}
	c, err := parseMarkdown(markdown)
	if err != nil {
		return Skill{}, err
	}
	c.Files = files
	return l.create(scope, "import", c)
}

func parseMarkdown(markdown string) (Content, error) {
	if !text(markdown, maxMarkdown) {
		return Content{}, ErrInvalid
	}
	s := strings.ReplaceAll(strings.TrimPrefix(markdown, "\ufeff"), "\r\n", "\n")
	rest, ok := strings.CutPrefix(s, "---\n")
	head, body, end := strings.Cut(rest, "\n---\n")
	var doc yaml.Node
	if !ok || !end || len(head) > 4096 || yaml.Unmarshal([]byte(head), &doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return Content{}, ErrInvalid
	}
	// Do not expand aliases or interpret tools and dependencies as grants.
	// A package that requires them cannot be silently imported without them.
	values := map[string]string{}
	seen := map[string]bool{}
	fields := doc.Content[0].Content
	for i := 0; i < len(fields); i += 2 {
		k, v := fields[i], fields[i+1]
		if k.Kind != yaml.ScalarNode || k.ShortTag() != "!!str" || seen[k.Value] {
			return Content{}, ErrInvalid
		}
		seen[k.Value] = true
		switch k.Value {
		case "name", "description", "license", "compatibility":
			if v.Kind != yaml.ScalarNode || v.ShortTag() != "!!str" {
				return Content{}, ErrInvalid
			}
			values[k.Value] = v.Value
		case "metadata":
			if v.Kind != yaml.MappingNode {
				return Content{}, ErrUnsupportedMetadata
			}
			for j := 0; j < len(v.Content); j += 2 {
				key, value := v.Content[j], v.Content[j+1]
				if key.Kind != yaml.ScalarNode || (key.Value != "author" && key.Value != "version") || value.Kind != yaml.ScalarNode {
					return Content{}, ErrUnsupportedMetadata
				}
			}
		case "allowed-tools":
			if !(v.Kind == yaml.SequenceNode && len(v.Content) == 0 || v.Kind == yaml.ScalarNode && strings.TrimSpace(v.Value) == "") {
				return Content{}, ErrUnsupportedMetadata
			}
		default:
			return Content{}, ErrUnsupportedMetadata
		}
	}
	return Content{Name: values["name"], Description: strings.Join(strings.Fields(values["description"]), " "), Body: body}, nil
}

func unpack(data []byte) (string, map[string]string, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(r.File) == 0 || len(r.File) > 64 {
		return "", nil, ErrInvalid
	}
	// Accept one SKILL.md at the archive root or under one common directory.
	root := ""
	found := false
	seen := map[string]bool{}
	for _, f := range r.File {
		name := strings.TrimSuffix(f.Name, "/")
		key := strings.ToLower(name)
		if !safePath(name) || seen[key] || f.Flags&1 != 0 || f.Mode().Type()&^fs.ModeDir != 0 {
			return "", nil, ErrInvalid
		}
		seen[key] = true
		if f.Mode().IsDir() {
			if f.UncompressedSize64 != 0 || !strings.HasSuffix(f.Name, "/") {
				return "", nil, ErrInvalid
			}
			continue
		}
		if path.Base(name) == "SKILL.md" {
			if found || strings.Count(name, "/") > 1 {
				return "", nil, ErrInvalid
			}
			found = true
			root = strings.TrimSuffix(name, "SKILL.md")
		}
	}
	if !found {
		return "", nil, ErrInvalid
	}
	var markdown string
	files := map[string]string{}
	total := 0
	for _, f := range r.File {
		name, inRoot := strings.CutPrefix(f.Name, root)
		if !inRoot {
			return "", nil, ErrInvalid
		}
		if f.Mode().IsDir() {
			if name != "" && !strings.HasPrefix(name, "scripts/") && !strings.HasPrefix(name, "references/") && !strings.HasPrefix(name, "assets/") {
				return "", nil, ErrInvalid
			}
			continue
		}
		maxBytes := maxFile
		if name == "SKILL.md" {
			maxBytes = maxMarkdown
		} else if !allowedFile(name) || len(files) >= maxFiles {
			return "", nil, ErrInvalid
		}
		if f.UncompressedSize64 > uint64(maxBytes) {
			return "", nil, ErrInvalid
		}
		rc, err := f.Open()
		if err != nil {
			return "", nil, ErrInvalid
		}
		raw, err := io.ReadAll(io.LimitReader(rc, int64(maxBytes+1)))
		if closeErr := rc.Close(); err != nil || closeErr != nil || len(raw) > maxBytes {
			return "", nil, ErrInvalid
		}
		if name == "SKILL.md" {
			markdown = string(raw)
			continue
		}
		total += len(raw)
		if total > maxTotal {
			return "", nil, ErrInvalid
		}
		files[name] = string(raw)
	}
	return markdown, files, nil
}
