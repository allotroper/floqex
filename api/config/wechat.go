package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("wechat", func() map[string]interface{} {
		return map[string]interface{}{

			"mini_app": map[string]interface{}{
				"app_id": config.Env("WECHAT_MINI_APP_APPID"),
				"secret": config.Env("WECHAT_MINI_APP_SECRET"),

				"token":   config.Env("WECHAT_MINI_APP_TOKEN", ""),
				"aes_key": config.Env("WECHAT_MINI_APP_AES_KEY", ""),

				"pay_mch_id":         config.Env("WECHAT_MINI_APP_PAY_MCH_ID"),
				"pay_cert_serial_no": config.Env("WECHAT_MINI_APP_PAY_CERT_SERIAL_NO"),

				"page_path": config.Env("WECHAT_MINI_APP_PAGE_PATH", ""),
			},

			"official_account": map[string]interface{}{
				"app_id": config.Env("WECHAT_OFFICIAL_ACCOUNT_APPID"),
				"secret": config.Env("WECHAT_OFFICIAL_ACCOUNT_SECRET"),

				"token":   config.Env("WECHAT_OFFICIAL_ACCOUNT_TOKEN", ""),
				"aes_key": config.Env("WECHAT_OFFICIAL_ACCOUNT_AES_KEY", ""),

				"pay_mch_id":         config.Env("WECHAT_OFFICIAL_ACCOUNT_PAY_MCH_ID"),
				"pay_cert_serial_no": config.Env("WECHAT_OFFICIAL_ACCOUNT_PAY_CERT_SERIAL_NO"),

				"subscribe_template_id":           config.Env("WECHAT_OFFICIAL_ACCOUNT_SUBSCRIBE_TEMPLATE_ID"),
				"reservation_visit_template_id":   config.Env("WECHAT_OFFICIAL_ACCOUNT_RESERVATION_VISIT_TEMPLATE_ID"),
				"reservation_success_template_id": config.Env("WECHAT_OFFICIAL_ACCOUNT_RESERVATION_SUCCESS_TEMPLATE_ID"),
				"reservation_cancel_template_id":  config.Env("WECHAT_OFFICIAL_ACCOUNT_RESERVATION_CANCEL_TEMPLATE_ID"),
			},
		}
	})
}
