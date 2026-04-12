package exceptions

import "errors"

var (
	ErrFileNotFound           = errors.New("file not found")
	ErrFileContentTypeInvalid = errors.New("file content type invalid")

	ErrFilerContentEmpty = errors.New("filer content empty")
)
