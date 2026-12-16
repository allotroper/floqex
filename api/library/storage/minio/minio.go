package minio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/minio/minio-go/v7"
	minioCredentials "github.com/minio/minio-go/v7/pkg/credentials"
	"io"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
)

type Disk struct{}

type Storage struct {
	AccessKey string
	SecretKey string
	Bucket    string
	Url       string
	Endpoint  string
	LocalPath string
	Client    *minio.Client
	Core      *minio.Core
}

var basics Storage
var initOnce sync.Once
var initErr error

func InitMinio() {
	initOnce.Do(func() {
		accessKey := config.GetString("minio.access_key")
		secretKey := config.GetString("minio.secret_key")
		endpoint := config.GetString("minio.endpoint")
		bucket := config.GetString("minio.bucket", "floqex")
		urlStr := config.GetString("minio.url")
		secure := config.GetBool("minio.secure")
		region := config.GetString("minio.region")

		if bucket == "" {
			bucket = "floqex"
		}
		if endpoint == "" {
			initErr = errors.New("minio.endpoint is empty")
			return
		}
		if accessKey == "" || secretKey == "" {
			initErr = fmt.Errorf("minio credentials missing (access_key=%t, secret_key=%t)", accessKey != "", secretKey != "")
			return
		}

		// Initialize minio client object.
		core, err := minio.NewCore(endpoint, &minio.Options{
			Creds:  minioCredentials.NewStaticV4(accessKey, secretKey, ""),
			Secure: secure,
		})
		if err != nil {
			initErr = err
			return
		}

		if len(urlStr) > 0 && urlStr[len(urlStr)-1] != '/' {
			urlStr += "/"
		}

		basics = Storage{
			Url:       urlStr,
			Endpoint:  endpoint,
			AccessKey: accessKey,
			SecretKey: secretKey,
			Bucket:    bucket,
			Client:    core.Client,
			Core:      core,
		}

		// Ensure bucket exists (idempotent).
		ctx := context.Background()
		exists, err := basics.Client.BucketExists(ctx, bucket)
		if err != nil {
			initErr = err
			return
		}
		if !exists {
			initErr = basics.Client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{Region: region})
			return
		}
	})

	if initErr != nil {
		log.Fatalln(initErr)
	}
}

func Open(ctx context.Context, path string) (*minio.Object, error) {
	return basics.Client.GetObject(ctx, basics.Bucket, filepath.ToSlash(path), minio.GetObjectOptions{})
}

func (d Disk) Get(fileToGet string) ([]byte, error) {
	object, err := Open(context.Background(), fileToGet)
	if err != nil {
		return nil, err
	}

	defer object.Close()
	data, err := io.ReadAll(object)
	if err != nil {
		return nil, err
	}

	return data, nil
}

func (d Disk) Put(data []byte, to string) error {
	fileBuffer := bytes.NewBuffer(data)

	_, err := basics.Client.PutObject(context.Background(), basics.Bucket, filepath.ToSlash(to), fileBuffer, int64(fileBuffer.Len()), minio.PutObjectOptions{
		ContentType: http.DetectContentType(data),
	})
	if err != nil {
		return err
	}

	return nil
}

func (d Disk) Exists(fileToCheck string) bool {

	_, err := basics.Client.StatObject(context.Background(), basics.Bucket, filepath.ToSlash(fileToCheck), minio.StatObjectOptions{})
	if err != nil {
		return false
	}

	return true
}

func (d Disk) Url(to string) string {
	return basics.Url + filepath.ToSlash(filepath.Join(basics.Bucket, to))
}

func (d Disk) Path(in string) string {
	parsedUrl, err := url.Parse(in)
	if err != nil {
		log.Fatalln(err)
	}

	path := parsedUrl.Path
	segments := strings.Split(path, "/")[1:]
	if len(segments) > 0 && segments[0] == basics.Bucket {
		return filepath.ToSlash("/" + strings.Join(segments[1:], "/"))
	}

	return filepath.ToSlash(in)
}

func (d Disk) GetClient() interface{} {
	return basics.Core
}

func (d Disk) Size(path string) int64 {

	info, err := basics.Client.StatObject(context.Background(), basics.Bucket, filepath.ToSlash(path), minio.StatObjectOptions{})
	if err != nil {
		return 0
	}

	return info.Size
}

func (d Disk) Hash(path string) string {

	info, err := basics.Client.StatObject(context.Background(), basics.Bucket, filepath.ToSlash(path), minio.StatObjectOptions{})
	if err != nil {
		return ""
	}

	return info.ETag
}
