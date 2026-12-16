package base

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/define"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

func NormalizeHost(host string) string {
	return strings.TrimRight(strings.TrimSpace(host), "/")
}

func (p *BaseProvider) Validate(section string) error {
	switch section {
	case constant.CREDENTIAL:
		p.Host = NormalizeHost(p.Host)
		u, err := url.Parse(p.Host)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
			u.User != nil || strings.ContainsAny(p.Host, "?#\\") || strings.IndexFunc(p.Host, unicode.IsSpace) >= 0 {
			return errors.New("请填写有效的 HTTP(S) 基础地址，不能包含用户信息、查询参数或片段")
		}
		if port := u.Port(); port != "" || strings.HasSuffix(u.Host, ":") {
			if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
				return errors.New("基础地址端口无效")
			}
		}
		p.SecretKey = strings.TrimSpace(p.SecretKey)
		if p.SecretKey == "" || p.SecretKey == define.VisibleHidden || p.SecretKey == define.DisplayHidden || strings.IndexFunc(p.SecretKey, unicode.IsControl) >= 0 {
			return errors.New("请填写有效的 API 密钥")
		}
	case constant.MODEL:
		p.Name = strings.TrimSpace(p.Name)
		p.Type = strings.TrimSpace(p.Type)
		if p.Name == "" || utf8.RuneCountInString(p.Name) > 255 || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 {
			return errors.New("模型名称需为 1 至 255 个字符且不能含控制字符")
		}
		if p.Type == "" {
			return errors.New("请选择模型类型")
		}
	default:
		return errors.New("模型供应配置类型无效")
	}
	return nil
}
