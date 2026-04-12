package config

import "github.com/allotroper/floqex/api/library/config"

func init() {

	config.Add("minio", func() map[string]interface{} {
		return map[string]interface{}{
			"access_key":              config.Env("MINIO_ACCESS_KEY_ID", ""),
			"secret_key":              config.Env("MINIO_SECRET_ACCESS_KEY", ""),
			"region":                  config.Env("MINIO_DEFAULT_REGION", ""),
			"bucket":                  config.Env("MINIO_BUCKET", ""),
			"url":                     config.Env("MINIO_URL", ""),
			"endpoint":                config.Env("MINIO_ENDPOINT", ""),
			"use_path_style_endpoint": config.Env("MINIO_USE_PATH_STYLE_ENDPOINT", false),
			"debug":                   config.Env("MINIO_DEBUG", false),
			"secure":                  config.Env("MINIO_SECURE", false),
		}
	})
}
