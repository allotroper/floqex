package extractor

import (
	"io"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
)

type TextExtractor struct {
	BaseExtractor
}

func NewTextExtractor(filepath string, reader io.Reader, encoding *string, autodetectEncoding bool) *TextExtractor {
	return &TextExtractor{
		BaseExtractor{
			FilePath:           filepath,
			FileReader:         reader,
			Encoding:           encoding,
			AutodetectEncoding: autodetectEncoding,
		},
	}
}

func (te *TextExtractor) Extract() ([]document.Document, error) {
	context, _ := io.ReadAll(te.FileReader)
	return []document.Document{document.Document{
		PageContent: string(context),
		MetaData: document.MetaData{
			Source: te.FilePath,
		},
	}}, nil

}
