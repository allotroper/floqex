package attach_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/services/attach"
)

func office(t *testing.T, name, mainType string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for path, content := range map[string]string{
		"[Content_Types].xml": fmt.Sprintf(`<Types><Override PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.%s.main+xml"/></Types>`, name, mainType),
		name:                  "<root/>",
	} {
		w, err := z.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDatasetUploadFormats(t *testing.T) {
	valid := map[string][]byte{
		"pdf":      []byte("%PDF-1.7\n%%EOF"),
		"txt":      []byte("示例"),
		"md":       []byte("# 标题"),
		"markdown": []byte("# 标题"),
		"csv":      []byte("名称,数量\n示例,1\n"),
		"doc":      []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1W\x00o\x00r\x00d\x00D\x00o\x00c\x00u\x00m\x00e\x00n\x00t\x00\x00\x00"),
		"docx":     office(t, "word/document.xml", "wordprocessingml.document"),
		"xlsx":     office(t, "xl/workbook.xml", "spreadsheetml.sheet"),
		"pptx":     office(t, "ppt/presentation.xml", "presentationml.presentation"),
		"jpeg":     []byte("\xff\xd8\xff\xe0"),
		"png":      []byte("\x89PNG\r\n\x1a\n"),
		"bmp":      []byte("BM\x10\x00\x00\x00\x00\x00\x00\x00\x0e\x00\x00\x00\x01\x01"),
		"webp":     []byte("RIFF\x11\x00\x00\x00WEBPVP8"),
		"tiff":     []byte("II*\x00\x08\x00\x00\x00\x00\x00\x00\x00"),
	}
	valid["jpg"], valid["tif"] = valid["jpeg"], valid["tiff"]
	for ext, data := range valid {
		got, mime, err := attach.DatasetFileType("知识资料." + strings.ToUpper(ext))
		if err != nil || got != ext || mime == "" {
			t.Fatalf("extension %s: %q %q %v", ext, got, mime, err)
		}
		if err = attach.ValidateDatasetFile(got, data); err != nil {
			t.Errorf("%s rejected: %v", ext, err)
		}
	}
	for _, name := range []string{"data.zip", "data", "data.pdf.exe", "image.svg"} {
		if _, _, err := attach.DatasetFileType(name); err == nil {
			t.Errorf("unexpectedly accepted %s", name)
		}
	}
	for _, test := range []struct {
		ext  string
		data []byte
	}{
		{"txt", nil},
		{"txt", valid["pdf"]},
		{"txt", append(bytes.Repeat([]byte("A"), 5000), 0, 255)},
		{"txt", make([]byte, (20<<20)+1)},
		{"png", valid["jpeg"]},
		{"pdf", valid["md"]},
		{"doc", valid["docx"]},
		{"docx", valid["pptx"]},
		{"xlsx", office(t, "xl/workbook.xml", "presentationml.presentation")},
		{"pptx", office(t, "slides.xml", "presentationml.presentation")},
	} {
		if err := attach.ValidateDatasetFile(test.ext, test.data); err == nil {
			t.Errorf("unexpectedly accepted invalid %s", test.ext)
		}
	}
}

func TestDatasetUploadStreamBoundaries(t *testing.T) {
	const block = 64 << 10
	for _, marker := range []string{"é", "中", "📄", "\uFFFD"} {
		for split := 1; split <= len(marker); split++ {
			content := strings.Repeat(" ", block-split) + marker + strings.Repeat(" ", block)
			if err := attach.ValidateDatasetFile("txt", []byte(content)); err != nil {
				t.Fatalf("valid text split at byte %d of %q: %v", split, marker, err)
			}
		}
	}
	for _, invalid := range []string{"\x00", "\xff", "\xe6\x96", "\x80\x80\x80\x80", "\xe6a"} {
		if err := attach.ValidateDatasetFile("csv", []byte(strings.Repeat("x", block-1)+invalid)); err == nil {
			t.Fatalf("accepted invalid text ending in %q", invalid)
		}
	}
	if err := attach.ValidateDatasetFile("md", []byte(strings.Repeat("　", block))); err == nil {
		t.Fatal("accepted all whitespace")
	}
	const signature = "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"
	const marker = "W\x00o\x00r\x00d\x00D\x00o\x00c\x00u\x00m\x00e\x00n\x00t\x00\x00\x00"
	prefix := signature + strings.Repeat("\x00", block-len(signature)-5)
	if err := attach.ValidateDatasetFile("doc", []byte(prefix+marker)); err != nil {
		t.Fatal("missed WordDocument marker across read boundary")
	}
	if err := attach.ValidateDatasetFile("doc", []byte(prefix+marker[:len(marker)-1])); err == nil {
		t.Fatal("accepted incomplete WordDocument marker")
	}
}
