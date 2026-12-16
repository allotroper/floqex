package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("deepcore", func() map[string]interface{} {
		return map[string]interface{}{
			"docling_url": config.Env("DOCLING_URL", "http://docling:5001"),
			"disk_driver": config.Env("DEEPCORE_DISK_DRIVER", "minio"),

			"indexing": map[string]interface{}{
				"max_segmentation_tokens_length": config.Env("DEEPCORE_INDEXING_MAX_SEGMENTATION_TOKENS_LENGTH", 4000),
			},

			"workflow": map[string]interface{}{
				"node_main_url": config.Env("DEEPCORE_WORKFLOW_NODE_MAIN_URL", "http://127.0.0.1:9000"),
			},
		}
	})
}
