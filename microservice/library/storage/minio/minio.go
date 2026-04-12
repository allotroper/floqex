package minio

import (
	"bytes"
	"context"
	"github.com/minio/minio-go/v7"
	minioCredentials "github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/spf13/cast"
	"io"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/allotroper/floqex/microservice/config"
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

func InitMinio() {
	s := config.LoadStorage()
	accessKey := s.MinIOAccessKey
	secretKey := s.MinIOSecretKey
	endpoint := s.MinIOEndpoint
	bucket := s.MinIOBucket
	urlStr := s.MinIOURL
	secure := cast.ToBool(s.MinIOSecure)

	minioCore, err := minio.NewCore(endpoint, &minio.Options{
		Creds:  minioCredentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: secure,
	})

	if err != nil {
		log.Fatalln(err)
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
		Client:    minioCore.Client,
		Core:      minioCore,
	}
}

func (d Disk) Get(fileToGet string) ([]byte, error) {
	object, err := basics.Client.GetObject(context.Background(), basics.Bucket, filepath.ToSlash(fileToGet), minio.GetObjectOptions{})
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
		return in
	}

	path := parsedUrl.Path
	segments := strings.Split(path, "/")[1:]
	if len(segments) > 0 && segments[0] == basics.Bucket {
		path = filepath.ToSlash("/" + strings.Join(segments[1:], "/"))
	} else {
		path = filepath.ToSlash(in)
	}

	if strings.HasPrefix(path, "/") {
		path = path[1:]
	}

	return path
}

func (d Disk) Delete(fileToDelete string) error {
	err := basics.Client.RemoveObject(context.Background(), basics.Bucket, filepath.ToSlash(fileToDelete), minio.RemoveObjectOptions{})
	if err != nil {
		return err
	}
	return nil
}
