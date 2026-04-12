package config

import "os"

type StorageConfig struct {
	MinIOAccessKey string
	MinIOSecretKey string
	MinIOEndpoint  string
	MinIOBucket    string
	MinIOURL       string
	MinIOSecure    string
	LocalPath      string
}

func LoadStorage() StorageConfig {
	return StorageConfig{
		MinIOAccessKey: os.Getenv("MINIO_ACCESS_KEY"),
		MinIOSecretKey: os.Getenv("MINIO_SECRET_KEY"),
		MinIOEndpoint:  os.Getenv("MINIO_ENDPOINT"),
		MinIOBucket:    os.Getenv("MINIO_BUCKET"),
		MinIOURL:       os.Getenv("MINIO_URL"),
		MinIOSecure:    os.Getenv("MINIO_SECURE"),
		LocalPath:      os.Getenv("STORAGE_LOCAL_PATH"),
	}
}
