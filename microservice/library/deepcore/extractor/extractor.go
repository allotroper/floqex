package extractor

import (
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
)

type Extractor interface {
	Extract() ([]document.Document, error)
}
