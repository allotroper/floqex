package convertor

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/helpers"
	"github.com/allotroper/floqex/api/library/storage"
	"github.com/richardlehane/mscfb"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type typeOverride struct {
	XMLName     xml.Name `xml:"Override"`
	ContentType string   `xml:"ContentType,attr"`
	PartName    string   `xml:"PartName,attr"`
}

type contentTypeDefinition struct {
	XMLName   xml.Name       `xml:"Types"`
	Overrides []typeOverride `xml:"Override"`
}

const (
	docxHeader = "application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"
	docxBody   = "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"
	docxFooter = "application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"
)

var (
	docxBreaks = []string{"br", "p", "tab"}
	docxSkip   = []string{"instrText", "script"}
)

// ConvertDocx converts an MS Word docx file to text.
func ConvertDocx(r io.Reader, disk storage.DiskInterface) (string, map[string]string, error) {
	var size int64

	// Common case: if the reader is a file (or trivial wrapper), avoid
	// loading it all into memory.
	var ra io.ReaderAt
	if f, ok := r.(interface {
		io.ReaderAt
		Stat() (os.FileInfo, error)
	}); ok {
		si, err := f.Stat()
		if err != nil {
			return "", nil, err
		}
		size = si.Size()
		ra = f
	} else {

		//b, err := io.ReadAll(io.LimitReader(r, maxBytes))
		b, err := io.ReadAll(r)
		if err != nil {
			return "", nil, nil
		}
		size = int64(len(b))
		ra = bytes.NewReader(b)
	}

	zr, err := zip.NewReader(ra, size)
	if err != nil {
		return "", nil, fmt.Errorf("error unzipping data: %v", err)
	}

	zipFiles := mapZipFiles(zr.File)

	contentTypeDefinition, err := getContentTypeDefinition(zipFiles["[Content_Types].xml"])
	if err != nil {
		return "", nil, err
	}

	var fileSave bool
	if disk != nil {
		fileSave = true
	}

	meta := make(map[string]string)
	var textHeader, textBody, textFooter string
	for _, override := range contentTypeDefinition.Overrides {
		f := zipFiles[override.PartName]
		if f == nil {
			return "", nil, errors.New("invalid DOCX part reference")
		}
		switch {
		case override.ContentType == "application/vnd.openxmlformats-package.core-properties+xml":
			rc, err := f.Open()
			if err != nil {
				return "", nil, fmt.Errorf("error opening '%v' from archive: %v", f.Name, err)
			}
			defer rc.Close()

			meta, err = XMLToMap(rc)
			if err != nil {
				return "", nil, fmt.Errorf("error parsing '%v': %v", f.Name, err)
			}

			if tmp, ok := meta["modified"]; ok {
				if t, err := time.Parse(time.RFC3339, tmp); err == nil {
					meta["ModifiedDate"] = fmt.Sprintf("%d", t.Unix())
				}
			}
			if tmp, ok := meta["created"]; ok {
				if t, err := time.Parse(time.RFC3339, tmp); err == nil {
					meta["CreatedDate"] = fmt.Sprintf("%d", t.Unix())
				}
			}
		case override.ContentType == docxBody:
			body, err := parseDocxText(f, fileSave)
			if err != nil {
				return "", nil, err
			}
			textBody += body + "\n"
		case override.ContentType == docxFooter:
			footer, err := parseDocxText(f, false)
			if err != nil {
				return "", nil, err
			}
			textFooter += footer + "\n"
		case override.ContentType == docxHeader:
			header, err := parseDocxText(f, false)
			if err != nil {
				return "", nil, err
			}
			textHeader += header + "\n"
		}
	}

	if fileSave && zipFiles["word/_rels/document.xml.rels"] != nil {
		embeddingCount := 1

		zipRels := zipFiles["word/_rels/document.xml.rels"]
		rels, err := DocxRelationships(zipRels)
		if err != nil {
			return "", nil, fmt.Errorf("error parsing '%v': %v", zipRels.Name, err)
		}

		for _, f := range zr.File {
			name := f.Name
			n := time.Now()

			switch {
			case strings.HasPrefix(name, "word/media/") && name != "word/media/" && filepath.Ext(name) != ".emf":
				if k, exist := rels["media"][fmt.Sprintf("media/%s", path.Base(name))]; exist {
					toDisk, _, err := saveDocxFileToDisk(f, disk, fmt.Sprintf("dataset/word/media/%s/%s/", n.Format("2006-01"), n.Format("02")))
					if err != nil {
						return "", nil, err
					}
					textBody = strings.Replace(textBody, fmt.Sprintf("[[%s:%s]]", "media", k), "![image]("+disk.Url(toDisk)+")", -1)
				}
			case strings.HasPrefix(name, "word/embeddings/") && name != "word/embeddings/":
				if k, exist := rels["embeddings"][fmt.Sprintf("embeddings/%s", path.Base(name))]; exist {
					toDisk, fname, err := saveDocxFileToDisk(f, disk, fmt.Sprintf("dataset/word/embeddings/%s/%s/", n.Format("2006-01"), n.Format("02")))
					if err != nil {
						return "", nil, err
					}
					textBody = strings.Replace(textBody, fmt.Sprintf("[[%s:%s]]", "embeddings", k), fmt.Sprintf("[%s](%s)", fname, disk.Url(toDisk)), -1)
					embeddingCount++
				}
			}
		}
	}

	return textHeader + "\n" + textBody + "\n" + textFooter, meta, nil
}

func getContentTypeDefinition(zf *zip.File) (*contentTypeDefinition, error) {
	if zf == nil {
		return nil, errors.New("missing DOCX content types")
	}
	f, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()

	x := &contentTypeDefinition{}
	if err := xml.NewDecoder(io.LimitReader(f, maxBytes)).Decode(x); err != nil {
		return nil, err
	}
	return x, nil
}

func mapZipFiles(files []*zip.File) map[string]*zip.File {
	filesMap := make(map[string]*zip.File, 2*len(files))
	for _, f := range files {
		filesMap[f.Name] = f
		filesMap["/"+f.Name] = f
	}
	return filesMap
}

func parseDocxText(f *zip.File, fileSave bool) (string, error) {
	r, err := f.Open()
	if err != nil {
		return "", fmt.Errorf("error opening '%v' from archive: %v", f.Name, err)
	}
	defer r.Close()

	text, err := DocxXMLToText(r, fileSave)
	if err != nil {
		return "", fmt.Errorf("error parsing '%v': %v", f.Name, err)
	}
	return text, nil
}

// DocxXMLToText converts Docx XML into plain text.
func DocxXMLToText(r io.Reader, fileSave bool) (string, error) {
	return XMLToText(r, docxBreaks, docxSkip, true, fileSave)
}

func saveDocxFileToDisk(f *zip.File, disk storage.DiskInterface, p string) (fpath string, fname string, err error) {
	r, err := f.Open()
	if err != nil {
		return "", "", fmt.Errorf("error opening '%v' from archive: %v", f.Name, err)
	}

	buf := make([]byte, 512)
	_, err = io.ReadFull(r, buf)
	r.Close()
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", "", err
	}
	exts, err := mime.ExtensionsByType(http.DetectContentType(buf))
	if err != nil {
		return "", "", err
	}

	ext := filepath.Ext(f.Name)
	if len(exts) > 0 {
		ext = exts[0]
	}

	var filename string
	r, _ = f.Open()
	defer r.Close()

	if ext == ".bin" {
		data, err := io.ReadAll(r)
		if err != nil {
			return "", "", fmt.Errorf("error reading '%v' from archive: %v", f.Name, err)
		}
		reader := bytes.NewReader(data)

		bin, err := mscfb.New(reader)
		if err != nil {
			return "", "", fmt.Errorf("error reading '%v' from archive: %v", f.Name, err)
		}

		for entry, err := bin.Next(); err == nil; entry, err = bin.Next() {
			if entry.Name == "Ole10Native" {
				ole, err := io.ReadAll(entry)
				if err != nil {
					return "", "", fmt.Errorf("error reading '%v' from archive: %v", f.Name, err)
				}

				name, nr, err := parseOle10NativeData(ole)
				if err != nil {
					return "", "", fmt.Errorf("error reading '%v' from archive: %v", f.Name, err)
				}

				filename = filepath.Join(p, helpers.RandomString(10)+filepath.Ext(name))
				save, err := DocxFileToSave(nr, disk, filename)
				if err != nil {
					return "", "", err
				}
				return save, name, nil
			}
		}
	} else {
		filename = filepath.Join(p, helpers.RandomString(10)+ext)
		save, err := DocxFileToSave(r, disk, filename)
		if err != nil {
			return "", "", err
		}
		return save, path.Base(f.Name), nil
	}
	return "", "", fmt.Errorf("error reading '%v' from archive: %v", f.Name, err)
}

func DocxFileToSave(r io.Reader, disk storage.DiskInterface, filename string) (string, error) {
	if disk == nil || !config.GetBool("convertor.file_save") {
		return filename, nil
	}

	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}

	err = disk.Put(data, filename)
	if err != nil {
		return "", err
	}
	return filename, nil
}

func DocxRelationships(f *zip.File) (map[string]map[string]string, error) {
	r, err := f.Open()
	if err != nil {
		return map[string]map[string]string{}, fmt.Errorf("error opening '%v' from archive: %v", f.Name, err)
	}
	defer r.Close()

	return XMLToRelationships(r)
}

func parseOle10NativeData(data []byte) (string, io.Reader, error) {
	if len(data) < 32 {
		return "", nil, fmt.Errorf("data length is less than 32 bytes, and not a valid Ole10Native format")
	}

	r := bytes.NewReader(data)
	r.Seek(6, io.SeekStart)

	filename, err := readNullTerminatedString(r)
	if err != nil {
		return "", nil, fmt.Errorf("read file name error: %v", err)
	}

	_, err = readNullTerminatedString(r)
	if err != nil {
		return "", nil, fmt.Errorf("read temp path error: %v", err)
	}

	r.Seek(4, io.SeekCurrent) // jump unknown

	for i := 0; i < 4; i++ { // skip 4 null terminated strings
		_, _ = readNullTerminatedString(r)
	}

	var length uint32
	if err := binary.Read(r, binary.LittleEndian, &length); err != nil {
		return "", nil, fmt.Errorf("read content size error: %v", err)
	}

	// reset start index
	start, _ := r.Seek(0, io.SeekCurrent)

	// read by contentSize
	end := int(start + int64(length))
	if end > len(data) {
		end = len(data) // fallback
	}
	content := data[start:end]

	return filename, bytes.NewReader(content), nil
}

func readNullTerminatedString(r io.Reader) (string, error) {
	var b []byte
	tmp := make([]byte, 1)
	for {
		if _, err := r.Read(tmp); err != nil {
			return "", err
		}
		if tmp[0] == 0 {
			break
		}
		b = append(b, tmp[0])
	}
	return string(b), nil
}
