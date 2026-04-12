package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("constants", func() map[string]interface{} {
		return map[string]interface{}{
			"images":  config.Env("CONSTANTS_IMAGES_PATH", "attach/images"),
			"storage": config.Env("CONSTANTS_STORAGE_PATH", "attach/storage"),
		}
	})
}
