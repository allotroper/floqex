package extractor

import (
	"github.com/allotroper/floqex/api/library/deepcore/document"
)

type Extractor interface {
	Extract() ([]document.Document, error)
}
