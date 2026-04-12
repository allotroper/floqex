package exceptions

import "errors"

var (
	ErrInvalidArgument        = errors.New("invalid argument")
	ErrFileNotFound           = errors.New("file not found")
	ErrFileContentTypeInvalid = errors.New("file content type invalid")

	ErrFilerContentEmpty = errors.New("filer content empty")
)
