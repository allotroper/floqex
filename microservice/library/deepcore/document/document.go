package document

const IndexStatusWaiting = "waiting"
const IndexStatusParsing = "parsing"
const IndexStatusIndexing = "indexing"
const IndexStatusDone = "done"
const IndexStatusFailed = "failed"
const IndexStatusCanceled = "canceled"

type MetaData struct {
	Source       string   `json:"source"`
	StartIndex   int      `json:"start_index"`
	SegmentType  string   `json:"segment_type"`
	DocumentId   string   `json:"document_id"`
	DocumentHash string   `json:"document_hash"`
	Keywords     string   `json:"keywords"`
	Score        *float32 `json:"score,omitempty"`
}

type Document struct {
	PageContent string     `json:"page_content"`
	Vector      *[]float32 `json:"vector"`
	MetaData    MetaData   `json:"meta_data"`
	Provider    *string    `json:"provider"`
}
