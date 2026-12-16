package attach

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/h2non/filetype/matchers"
)

// The parser ceiling is independent of the current upload policy. Tightening
// a workspace limit must not prevent use of previously accepted originals.
const MaxDatasetFileSize = file_policy.MaxFileMB << 20

var (
	ErrDatasetFormat = errors.New("不支持的文件格式，或文件内容与扩展名不符")
	ErrDatasetSize   = errors.New("文件为空或超过大小限制")
	ErrDatasetChunk  = errors.New("上传分片无效或分块设置已变更，请重新上传")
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
	return validateDatasetReader(extension, bytes.NewReader(data), int64(len(data)))
}

type datasetReader interface {
	io.Reader
	io.ReaderAt
}

// 同时支持上传表单和 MinIO 原件，校验时不为整个文件分配副本。
func validateDatasetReader(extension string, source datasetReader, size int64) error {
	if size <= 0 || size > MaxDatasetFileSize {
		return ErrDatasetSize
	}
	switch extension {
	case "txt", "md", "markdown", "csv", "doc":
		return validateStream(extension, source, size)
	}
	data := make([]byte, min(size, 512))
	if _, err := source.ReadAt(data, 0); err != nil {
		return err
	}
	var ok bool
	switch extension {
	case "docx", "pptx", "xlsx":
		ok = bytes.HasPrefix(data, []byte("PK\x03\x04")) && matchesOfficeArchive(source, size, extension)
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

// 文本逐块检查 UTF-8 和空字符，旧版 Word 在 OLE 文件中查找流名。
func validateStream(extension string, source io.Reader, remaining int64) error {
	r := bufio.NewReaderSize(source, int(min(remaining, 64<<10)))
	header, err := r.Peek(int(min(remaining, 512)))
	if err != nil {
		return err
	}
	word := extension == "doc"
	if word {
		if !bytes.HasPrefix(header, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")) {
			return ErrDatasetFormat
		}
	} else {
		// BMP 嗅探只看 BM 两个字节，不能据此拒绝以 BM 开头的 UTF-8 文本。
		detected := http.DetectContentType(header)
		if !strings.HasPrefix(detected, "text/") && detected != "image/bmp" {
			return ErrDatasetFormat
		}
	}

	const streamName = "W\x00o\x00r\x00d\x00D\x00o\x00c\x00u\x00m\x00e\x00n\x00t\x00\x00\x00"
	nonblank := false
	for remaining > 0 {
		block, err := r.Peek(int(min(remaining, int64(r.Size()))))
		if err != nil {
			return err
		}
		n := len(block)
		if word {
			if bytes.Contains(block, []byte(streamName)) {
				return nil
			}
			if int64(n) < remaining {
				n -= len(streamName) - 1
			}
		} else {
			// 下一块从完整字符开始。非法序列和文件末尾的残缺字符必须报错。
			if int64(n) < remaining && block[n-1] >= utf8.RuneSelf {
				n--
				for n > len(block)-utf8.UTFMax && !utf8.RuneStart(block[n]) {
					n--
				}
			}
			if !utf8.Valid(block[:n]) || bytes.IndexByte(block[:n], 0) >= 0 {
				return ErrDatasetFormat
			}
			nonblank = nonblank || len(bytes.TrimSpace(block[:n])) > 0
		}
		if _, err := r.Discard(n); err != nil {
			return err
		}
		remaining -= int64(n)
	}
	if !nonblank {
		return ErrDatasetFormat
	}
	return nil
}

func matchesOfficeArchive(data io.ReaderAt, size int64, ext string) bool {
	reader, err := zip.NewReader(data, size)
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
