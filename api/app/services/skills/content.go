package skills

import (
	"encoding/json"
	"io/fs"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	model "github.com/allotroper/floqex/api/app/models/skills"
)

const (
	maxBody  = 16 << 10
	maxFiles = 16
	maxFile  = 32 << 10
	maxTotal = 128 << 10
)

func header(s string, maxChars int) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxChars && strings.IndexFunc(s, unicode.IsControl) < 0
}

func text(s string, maxBytes int) bool {
	return len(s) <= maxBytes && utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && r != '\r' && r != '\n' && r != '\t'
	}) < 0
}

func safePath(name string) bool {
	if name == "." || len(name) > 160 || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || strings.TrimSpace(part) != part {
			return false
		}
	}
	return true
}

func allowedFile(name string) bool {
	if !safePath(name) {
		return false
	}
	dir, _, _ := strings.Cut(name, "/")
	ext := strings.ToLower(path.Ext(name))
	switch dir {
	case "scripts":
		return path.Ext(name) == ".py"
	case "references", "assets":
		switch ext {
		case ".md", ".txt", ".csv", ".json", ".yaml", ".yml":
			return true
		}
	}
	return false
}

// Validate applies the same document limits before scheduling a draft as at
// persistence time. It neither writes nor grants access to a skill.
func (c Content) Validate() error {
	_, err := c.document()
	return err
}

func (c Content) document() (model.Document, error) {
	c.Name, c.Description = strings.TrimSpace(c.Name), strings.TrimSpace(c.Description)
	if !header(c.Name, 80) || !header(c.Description, 512) || !text(c.Body, maxBody) || strings.TrimSpace(c.Body) == "" || len(c.Files) > maxFiles || !validTools(c.RequiredToolIDs) {
		return model.Document{}, ErrInvalid
	}
	if c.Files == nil {
		c.Files = map[string]string{}
	}
	total := 0
	seen := make(map[string]bool)
	for name, data := range c.Files {
		total += len(data)
		key := strings.ToLower(name)
		if total > maxTotal || !allowedFile(name) || seen[key] || !text(data, maxFile) || strings.TrimSpace(data) == "" {
			return model.Document{}, ErrInvalid
		}
		seen[key] = true
	}
	files, err := json.Marshal(c.Files)
	return model.Document{Name: c.Name, Description: c.Description, Body: c.Body, Files: string(files), RequiredToolIDs: toolManifest(c.RequiredToolIDs)}, err
}

func content(d model.Document) (*Content, error) {
	if d.Name == "" {
		return nil, ErrInvalid
	}
	ids, err := parseTools(d.RequiredToolIDs)
	if err != nil {
		return nil, err
	}
	c := Content{Name: d.Name, Description: d.Description, Body: d.Body, RequiredToolIDs: ids}
	if json.Unmarshal([]byte(d.Files), &c.Files) != nil || c.Files == nil {
		return nil, ErrInvalid
	}
	if _, err := c.document(); err != nil {
		return nil, err
	}
	return &c, nil
}
