package base

import (
	"errors"
	"net/url"

	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

func (p *BaseProvider) Validate(base string) error {
	if base == constant.CREDENTIAL {
		if p.Host == "" {
			return errors.New("host is required")
		}

		u, err := url.ParseRequestURI(p.Host)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return errors.New("Host 需要是有效的 URL")
		}

		if p.SecretKey == "" {
			return errors.New("Secret Key 为必填项")
		}

		/*if p.Model == "" {
			return errors.New("model is required")
		}

		if p.Type == "" || (p.Type != constant.LLM && p.Type != constant.TextEmbedding) {
			return errors.New("type is invalid")
		}*/
	} else if base == constant.MODEL {
		if p.Name == "" {
			return errors.New("model_name is required")
		}

		if p.Type == "" {
			return errors.New("model_type is required")
		}
	}

	return nil
}
