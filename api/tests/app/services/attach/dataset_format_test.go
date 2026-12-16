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
