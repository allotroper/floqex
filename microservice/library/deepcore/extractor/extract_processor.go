package extractor

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/allotroper/floqex/microservice/config"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/exceptions"
	"github.com/allotroper/floqex/microservice/library/helpers"
	"github.com/allotroper/floqex/microservice/library/storage"
)

type ExtractContainer struct {
	StorageType string
	UploadFile  *UploadFile
}

func Extract(ec ExtractContainer, isAutomatic bool, filePath *string) ([]document.Document, error) {
	if ec.StorageType == StorageUploadStorage {
		var fileExt, fileMime string
		if filePath == nil {
			filePath = &ec.UploadFile.Path
			fileExt = ec.UploadFile.Extension
			fileMime = *ec.UploadFile.MimeType
		} else {
			fileExt = strings.TrimPrefix(filepath.Ext(*filePath), ".")
		}

		fdata, err := storage.Disk(config.LoadDeepcore().DiskDriver).Get(*filePath)
		if err != nil {
			return []document.Document{}, errors.New(fmt.Sprintf("File Error: %s", err.Error()))
		}
		reader := bytes.NewReader(fdata)

		if fileMime == "" || fileExt == "" {
			fileMime, fileExt, err = helpers.GetFileContentType(reader)
			if err != nil || fileExt == "" {
				return []document.Document{}, exceptions.ErrFileContentTypeInvalid
			}
		}

		var extractor Extractor
		if fileExt == "doc" || fileExt == "docx" {
			extractor = NewWordExtractor(*filePath, reader)
		} else if fileExt == "pdf" {
			// TODO
		} else {
			extractor = NewTextExtractor(*filePath, reader, nil, isAutomatic)
		}

		return extractor.Extract()
	}

	return []document.Document{}, exceptions.ErrFileNotFound
}
