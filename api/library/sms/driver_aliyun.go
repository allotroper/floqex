package sms

import (
	"encoding/json"
	"github.com/aliyun/alibaba-cloud-sdk-go/services/dysmsapi"
	"github.com/allotroper/floqex/api/library/logger"
)

type Aliyun struct{}

func (s *Aliyun) Send(phone string, message Message, config map[string]string) bool {

	client, _ := dysmsapi.NewClientWithAccessKey(config["region_id"], config["access_key_id"], config["access_key_secret"])

	request := dysmsapi.CreateSendSmsRequest()
	request.Scheme = "https"
	request.PhoneNumbers = phone
	request.SignName = config["sign_name"]
	request.TemplateCode = message.Template

	templateParam, err := json.Marshal(message.Data)
	if err != nil {
		logger.ErrorString("短信[阿里云]", "解析绑定错误", err.Error())
		return false
	}

	request.TemplateParam = string(templateParam)

	logger.DebugJSON("短信[阿里云]", "配置信息", config)

	response, err := client.SendSms(request)
	if err != nil {
		logger.ErrorString("短信[阿里云]", "发信失败", err.Error())
		return false
	}

	logger.DebugJSON("短信[阿里云]", "请求内容", request)
	logger.DebugJSON("短信[阿里云]", "接口响应", response)

	if response.IsSuccess() {
		logger.DebugString("短信[阿里云]", "发信成功", "")
		return true
	} else {
		resultJSON, err := json.Marshal(response)
		if err != nil {
			logger.ErrorString("短信[阿里云]", "解析响应 JSON 错误", err.Error())
			return false
		}

		logger.ErrorString("短信[阿里云]", "服务商返回错误", string(resultJSON))
		return false
	}
}
