package extractor

import (
	"io"
	"strings"
	"github.com/allotroper/floqex/microservice/library/convertor"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/helpers"
	"github.com/allotroper/floqex/microservice/library/storage"
)

type WordExtractor struct {
	BaseExtractor
}

func NewWordExtractor(filePath string, reader io.Reader) *WordExtractor {
	we := &WordExtractor{}
	we.FilePath = filePath
	we.FileReader = reader

	if strings.Contains(we.FilePath, "~") {
		we.FilePath, _ = helpers.PathExpandUser(we.FilePath)
	}

	return we
}

func (we *WordExtractor) Extract() ([]document.Document, error) {
	content, err := we.ParseDocx()
	if err != nil {
		return []document.Document{}, err
	}
	return []document.Document{document.Document{
		PageContent: content,
		MetaData: document.MetaData{
			Source: we.FilePath,
		},
	}}, nil
}

func (we *WordExtractor) ParseDocx() (data string, err error) {
	data, _, err = convertor.ConvertDocx(we.FileReader, storage.Disk("minio"))
	return
}
