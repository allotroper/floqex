package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("verify", func() map[string]interface{} {
		return map[string]interface{}{

			"code_length": config.Env("VERIFY_CODE_LENGTH", 6),

			"expire_time": config.Env("VERIFY_CODE_EXPIRE", 15),

			"debug_expire_time": 10080,  // debug expire time
			"debug_code":        123456, // debug code

			"debug_phone_prefix": "000",
			"debug_email_suffix": "@testing.com",
		}
	})
}
