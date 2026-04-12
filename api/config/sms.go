package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("sms", func() map[string]interface{} {
		return map[string]interface{}{

			"aliyun": map[string]interface{}{
				"access_key_id":     config.Env("SMS_ALIYUN_ACCESS_KEY_ID"),
				"access_key_secret": config.Env("SMS_ALIYUN_ACCESS_KEY_SECRET"),
				"sign_name":         config.Env("SMS_ALIYUN_ACCESS_SIGN_NAME"),
				"template_code":     config.Env("SMS_ALIYUN_TEMPLATES_REGISTER"),
			},
		}
	})
}
