package attach

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/h2non/filetype/matchers"
)

const MaxDatasetFileSize = 20 << 20

var (
	ErrDatasetFormat = errors.New("不支持的文件格式，或文件内容与扩展名不符")
	ErrDatasetSize   = errors.New("文件不能为空，且不能超过 20 MB")
	ErrDatasetChunk  = errors.New("上传分片无效，请重新上传")
)

var datasetMIMEs = map[string]string{
	"txt":      "text/plain",
	"md":       "text/markdown",
	"markdown": "text/markdown",
	"csv":      "text/csv",
	"doc":      "application/msword",
	"docx":     "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"pptx":     "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"xlsx":     "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pdf":      "application/pdf",
	"png":      "image/png",
	"jpeg":     "image/jpeg",
	"jpg":      "image/jpeg",
	"tiff":     "image/tiff",
	"tif":      "image/tiff",
	"bmp":      "image/bmp",
	"webp":     "image/webp",
}

// DatasetFileType 只用文件名选择候选类型。分片合并后必须用完整内容确认。
func DatasetFileType(name string) (extension, mime string, err error) {
	extension = strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	mime = datasetMIMEs[extension]
	if mime == "" {
		return "", "", ErrDatasetFormat
	}
	return extension, mime, nil
}

// ValidateDatasetFile 核验完整文件的类型和体积。能否提取有效内容由相应解析器判定。
func ValidateDatasetFile(extension string, data []byte) error {
	if len(data) == 0 || len(data) > MaxDatasetFileSize {
		return ErrDatasetSize
	}

	var ok bool
	switch extension {
	case "txt", "md", "markdown", "csv":
		// BMP 嗅探只看 BM 两个字节，不能据此拒绝以 BM 开头的 UTF-8 文本。
		detected := http.DetectContentType(data)
		ok = (strings.HasPrefix(detected, "text/") || detected == "image/bmp") &&
			utf8.Valid(data) && !bytes.ContainsRune(data, 0) && len(bytes.TrimSpace(data)) > 0
	case "doc":
		// OLE 也可能是 Excel 或 PowerPoint，检查 UTF-16LE 的 WordDocument 流名。
		ok = bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")) &&
			bytes.Contains(data, []byte("W\x00o\x00r\x00d\x00D\x00o\x00c\x00u\x00m\x00e\x00n\x00t\x00\x00\x00"))
	case "docx", "pptx", "xlsx":
		ok = matchesOfficeArchive(data, extension)
	case "tif", "tiff":
		ok = matchers.Tiff(data)
	case "bmp":
		ok = len(data) >= 14 && bytes.HasPrefix(data, []byte("BM")) && bytes.Equal(data[6:10], []byte{0, 0, 0, 0})
	case "pdf", "jpg", "jpeg", "png", "webp":
		ok = http.DetectContentType(data) == datasetMIMEs[extension]
	}
	if !ok {
		return ErrDatasetFormat
	}
	return nil
}

func matchesOfficeArchive(data []byte, ext string) bool {
	if !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return false
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	main := map[string]string{"docx": "word/document.xml", "pptx": "ppt/presentation.xml", "xlsx": "xl/workbook.xml"}[ext]
	// 只读取类型清单，不展开用户上传的 ZIP。限制后续解析器需处理的数据量。
	remaining := uint64(200 << 20)
	files := make(map[string]*zip.File, len(reader.File))
	for _, f := range reader.File {
		if f.UncompressedSize64 > remaining || files[f.Name] != nil || f.Flags&1 != 0 {
			return false
		}
		remaining -= f.UncompressedSize64
		files[f.Name] = f
	}
	manifest := files["[Content_Types].xml"]
	if manifest == nil || files[main] == nil {
		return false
	}
	r, err := manifest.Open()
	if err != nil {
		return false
	}
	defer r.Close()
	var types struct {
		XMLName   xml.Name `xml:"Types"`
		Overrides []struct {
			Name string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}
	if xml.NewDecoder(io.LimitReader(r, 2<<20)).Decode(&types) != nil {
		return false
	}
	found := false
	for _, part := range types.Overrides {
		if files[strings.TrimPrefix(part.Name, "/")] == nil {
			return false
		}
		if part.Name == "/"+main && part.Type == datasetMIMEs[ext]+".main+xml" {
			found = true
		}
	}
	return found
}
