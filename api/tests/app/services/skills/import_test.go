package skills_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/app/services/skills"
)

const markdown = "---\nname: review\ndescription: >\n  check the\n  facts\nallowed-tools: []\nmetadata:\n  author: user\n  version: 1\n---\nFollow provided sources."

type file struct {
	name, body string
	mode       fs.FileMode
}

func archive(t *testing.T, files ...file) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, item := range files {
		header := zip.FileHeader{Name: item.name, Method: zip.Deflate}
		header.SetMode(item.mode)
		w, err := z.CreateHeader(&header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(item.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSkillImports(t *testing.T) {
	f := setup(t)
	s, err := skills.MemberLibrary(f.db, "10", "22").Import("personal", "SKILL.md", []byte(strings.ReplaceAll(markdown, "\n", "\r\n")))
	if err != nil || s.Description != "check the facts" || s.Name != "review" || s.Source != "import" || !s.HasDraft || s.Enabled {
		t.Fatalf("markdown import: %+v %v", s, err)
	}
	wrapped := archive(t,
		file{"recipe/", "", fs.ModeDir},
		file{"recipe/SKILL.md", markdown, 0},
		file{"recipe/scripts/check.py", "def main(args): return args", 0755},
		file{"recipe/references/说明.md", "用例", 0},
		file{"recipe/assets/example.json", "{}", 0},
	)
	f.request("22", "POST", "/import", wrapped, 200, &s)
	if s.Enabled || !s.HasDraft || s.Source != "import" {
		t.Fatal("import activated without review")
	}
	var d skills.Detail
	f.request("22", "GET", "/"+s.ID, nil, 200, &d)
	if d.Draft == nil || d.Draft.Body != "Follow provided sources." || len(d.Draft.Files) != 3 || d.Draft.Files["references/说明.md"] != "用例" {
		t.Fatal("lost imported contents")
	}
	if _, err = skills.MemberLibrary(f.db, "10", "22").Import("workspace", "package.zip", wrapped); !errors.Is(err, skills.ErrDenied) {
		t.Fatal("member created shared import", err)
	}
	for _, declaration := range []string{"allowed-tools: [mcp.search]", "allowed-tools: Shell", "dependencies: [plugin]", "requires: x", "metadata:\n  dependencies: [package]"} {
		input := "---\nname: test\ndescription: desc\n" + declaration + "\n---\nbody"
		if _, err := skills.MemberLibrary(f.db, "10", "22").Import("personal", "SKILL.md", []byte(input)); !errors.Is(err, skills.ErrUnsupportedMetadata) {
			t.Fatal("dependency was silently dropped", declaration, err)
		}
	}
	for _, bad := range []string{
		"no front matter",
		"---\nname: test\n---\nmissing description",
		"---\nname: [test]\ndescription: desc\n---\nbody",
		"---\nname: test\nname: override\ndescription: desc\n---\nbody",
		"---\nname: &a test\ndescription: *a\n---\nbody",
		markdown + "\x00",
		markdown + strings.Repeat("x", 16<<10),
	} {
		if _, err = skills.MemberLibrary(f.db, "10", "22").Import("personal", "SKILL.md", []byte(bad)); !errors.Is(err, skills.ErrInvalid) {
			t.Fatal("accepted invalid front matter/body", err)
		}
	}
	doc := file{"SKILL.md", markdown, 0}
	for _, bad := range [][]file{
		{doc, doc},
		{doc, {"nested/SKILL.md", markdown, 0}},
		{{"root/SKILL.md", markdown, 0}, {"scripts/outside.py", "bad", 0}},
		{doc, {"scripts/../a.py", "bad", 0}},
		{doc, {"scripts\\x.py", "bad", 0}},
		{doc, {"references/.env", "bad", 0}},
		{doc, {"/references/x.md", "bad", 0}},
		{doc, {"scripts/check.py", "bad", fs.ModeSymlink}},
		{doc, {"scripts/check.sh", "bad", 0}},
		{doc, {"references/a.md", "bad", 0}, {"references/A.md", "bad", 0}},
		{doc, {"references/a.md", strings.Repeat("x", (32<<10)+1), 0}},
		{doc, {"references/a.md", "\xff", 0}},
		{doc, {"references/a.md", "\x00", 0}},
	} {
		f.request("22", "POST", "/import", archive(t, bad...), 422, nil)
	}
	f.request("22", "POST", "/import", make([]byte, skills.MaxImportBytes+1), 422, nil)
	var count int64
	if err = f.db.Model(&model.Skill{}).Where("workspace_id=10").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("invalid uploads persisted: %d, %v", count, err)
	}
}
