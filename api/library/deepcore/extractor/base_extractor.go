package extractor

import "io"

type BaseExtractor struct {
	FilePath   string
	FileReader io.Reader

	Encoding           *string
	AutodetectEncoding bool
}

type UploadFile struct {
	Hash      *string `json:"-"`
	Name      string  `json:"name"`
	FileSize  int64   `json:"file_size"`
	Extension string  `json:"extension"`
	MimeType  *string `json:"mime_type"`
	Used      bool    `json:"-"`
	Path      string  `json:"path,omitempty"`
}
