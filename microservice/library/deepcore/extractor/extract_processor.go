package extractor

import (
	"bytes"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/microservice/config"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/exceptions"
	"github.com/allotroper/floqex/microservice/library/storage"
)

type ExtractContainer struct {
	StorageType string
	UploadFile  *UploadFile
}

func Extract(ec ExtractContainer, isAutomatic bool, filePath *string) ([]document.Document, error) {
	if ec.StorageType != StorageUploadStorage || (filePath == nil && ec.UploadFile == nil) {
		return nil, exceptions.ErrFileNotFound
	}
	var ext string
	if filePath == nil {
		filePath = &ec.UploadFile.Path
		ext = ec.UploadFile.Extension
	}
	if ext == "" {
		ext = strings.TrimPrefix(filepath.Ext(*filePath), ".")
	}
	disk := storage.Disk(config.LoadDeepcore().DiskDriver)
	if disk == nil || *filePath == "" {
		return nil, exceptions.ErrFileNotFound
	}
	data, err := disk.Get(*filePath)
	if err != nil {
		return nil, exceptions.ErrFileNotFound
	}

	// Binary imports arrive as prepared Markdown. Never decode an unknown
	// binary payload as text, including legacy jobs carrying an unconverted PDF.
	switch strings.ToLower(ext) {
	case "docx", "doc":
		return NewWordExtractor(*filePath, bytes.NewReader(data)).Extract()
	case "txt", "md", "markdown", "csv":
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, exceptions.ErrFileContentTypeInvalid
		}
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		return NewTextExtractor(*filePath, bytes.NewReader(data), nil, isAutomatic).Extract()
	default:
		return nil, exceptions.ErrFileContentTypeInvalid
	}
}
