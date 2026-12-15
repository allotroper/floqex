package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("verify", func() map[string]interface{} {
		return map[string]interface{}{

			// SMS-only length. Email codes always contain exactly six digits.
			"code_length": config.Env("VERIFY_CODE_LENGTH", 6),

			// Both the email template and Redis lifetime use minutes.
			"expire_time": config.Env("VERIFY_CODE_EXPIRE", 15),

			"debug_expire_time":  10080,
			"debug_code":         123456,
			"debug_phone_prefix": "000",
		}
	})
}
