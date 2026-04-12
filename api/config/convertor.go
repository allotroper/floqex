package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("convertor", func() map[string]interface{} {
		return map[string]interface{}{
			"file_save": config.Env("CONVERTOR_FILE_SAVE", false),
		}
	})
}
