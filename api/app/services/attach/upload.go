package attach

import (
	"context"
	"encoding/json"
	"github.com/minio/minio-go/v7"
	"io/ioutil"
	"mime/multipart"
	"path/filepath"
	"sort"
	"time"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/cache"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/helpers"
	"github.com/allotroper/floqex/api/library/storage"
)

const chunkETagsPrefix = "chunk-etag-"
const chunkFilenamePrefix = "chunk-filename-"

func imagesPath(id string) string {
	now := app.TimeNow()

	return filepath.Join(
		config.GetString("constants.images"),
		now.Format("2006")+now.Format("01"),
		now.Format("02"),
		id,
	)
}

func UploadImage(id string, file *multipart.File, ext string) (path string, err error) {
	bytes, _ := ioutil.ReadAll(*file)

	path = filepath.Join(imagesPath(id), helpers.RandomString(10)+ext)

	err = storage.Disk("minio").Put(bytes, path)
	if err != nil {
		return path, err
	}

	return path, nil
}

func UploadChunk(
	id string,
	chunk multipart.File,
	chunkSize int64,
	filename *string,
	mimeType *string,
	index int,
	total int,
	uploadId *string,
	key *string,
	uploadPath *string,
) (filePath string, uploadIdResponse string, keyResponse string, err error) {

	ctx := context.Background()

	if key == nil || *key == "" {
		newKey := helpers.RandomString(10)
		key = &newKey
	}

	var tempName string
	if cache.Has(chunkFilenamePrefix + *key) {
		tempName = cache.Get(chunkFilenamePrefix + *key).(string)
	} else {
		m, ext, err := helpers.GetFileContentType(chunk)
		if err != nil {
			return "", "", "", err
		}
		tempName = helpers.RandomString(10) + "." + ext

		mimeType = &m
		cache.Set(chunkFilenamePrefix+*key, tempName, 12*time.Hour)
	}

	filename = &tempName

	if uploadPath == nil || *uploadPath == "" {
		newUploadPath := filepath.ToSlash(filepath.Join(
			config.GetString("constants.storage"),
			id,
			*filename,
		))
		uploadPath = &newUploadPath
	}

	c := storage.Disk("minio").GetClient().(*minio.Core)
	bucket := config.GetString("minio.bucket")

	if uploadId == nil || *uploadId == "" {
		newUploadId, err2 := c.NewMultipartUpload(ctx, bucket, *uploadPath, minio.PutObjectOptions{
			ContentType: *mimeType,
		})
		if err2 != nil {
			return "", "", "", err2
		}
		if uploadId == nil {
			tmp := newUploadId
			uploadId = &tmp
		} else {
			*uploadId = newUploadId
		}
	}

	part, err := c.PutObjectPart(
		ctx,
		bucket,
		*uploadPath,
		*uploadId,
		index,
		chunk,
		chunkSize,
		minio.PutObjectPartOptions{},
	)
	if err != nil {
		return "", "", "", err
	}

	ckey := chunkETagsPrefix + *uploadId
	var eTags []minio.CompletePart
	if cache.Has(ckey) {
		marshal, err := json.Marshal(cache.Get(ckey))
		if err != nil {
			return "", "", "", err
		}
		err = json.Unmarshal(marshal, &eTags)
		if err != nil {
			return "", "", "", err
		}
	}
	if eTags == nil {
		eTags = make([]minio.CompletePart, 0, total)
	}

	eTags = append(eTags, minio.CompletePart{
		ETag:       part.ETag,
		PartNumber: index,
	})

	cache.Set(ckey, eTags, 12*time.Hour)

	if index < total {
		return "", *uploadId, *key, nil
	}

	sort.Slice(eTags, func(i, j int) bool { return eTags[i].PartNumber < eTags[j].PartNumber })

	_, err = c.CompleteMultipartUpload(
		ctx,
		bucket,
		*uploadPath,
		*uploadId,
		eTags,
		minio.PutObjectOptions{},
	)
	if err != nil {
		return "", "", "", err
	}

	cache.Forget(ckey)

	return *uploadPath, *uploadId, *key, nil
}
