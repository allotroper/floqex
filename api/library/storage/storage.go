package storage

import (
	"github.com/allotroper/floqex/api/library/storage/local"
	"github.com/allotroper/floqex/api/library/storage/minio"
	"github.com/allotroper/floqex/api/library/storage/s3"
)

type DiskInterface interface {
	Get(fileToGet string) ([]byte, error)
	Put(data []byte, to string) error
	Exists(fileToCheck string) bool
	Url(to string) string
	Path(in string) string
	GetClient() interface{}
	Size(path string) int64
	Hash(path string) string
}

func Disk(diskType string) DiskInterface {
	switch diskType {
	case "local":
		return local.Disk{}
	case "s3":
		return s3.Disk{}
	case "minio":
		return minio.Disk{}
	default:
		return nil
	}
}
