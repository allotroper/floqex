package site

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	hostLabel     = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	numericLabel  = regexp.MustCompile(`^([0-9]+|0[xX][a-fA-F0-9]*)$`)
	prefixSegment = regexp.MustCompile(`^[a-zA-Z0-9._~-]+$`)
)

// Accept only an unambiguous origin. The value is embedded in request
// examples that users can paste into a shell, without URL decoding.
func serverOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 512 || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || strings.ContainsAny(raw, "?#%\\") {
		return "", errors.New("服务器地址需为 HTTP 或 HTTPS 地址，仅包含协议、主机和可选端口")
	}
	host := u.Hostname()
	if addr, err := netip.ParseAddr(host); err == nil && addr.Is6() && strings.HasPrefix(u.Host, "[") {
		host = "[" + addr.String() + "]"
	} else if strings.ContainsAny(u.Host, "[]") || !validServerHost(host) {
		return "", errors.New("请输入有效的域名、IPv4 地址或带方括号的 IPv6 地址")
	}
	if port := u.Port(); port != "" || strings.HasSuffix(u.Host, ":") {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", errors.New("服务器端口需为 1 至 65535 的整数")
		}
		if !(u.Scheme == "https" && n == 443 || u.Scheme == "http" && n == 80) {
			host += ":" + strconv.FormatUint(n, 10)
		}
	}
	return u.Scheme + "://" + strings.ToLower(host), nil
}

func validServerHost(host string) bool {
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Is4()
	}
	if len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	// Browsers may interpret a numeric final label as a noncanonical IPv4 address.
	return !numericLabel.MatchString(labels[len(labels)-1])
}

// SetServer clears both fields together in automatic mode and never applies
// a partial update when either field fails validation.
func (s *Settings) SetServer(rawURL, prefix string) error {
	rawURL, prefix = strings.TrimSpace(rawURL), strings.TrimSpace(prefix)
	if rawURL == "" {
		s.ServerURL, s.APIPrefix = "", "/api"
		return nil
	}
	origin, err := serverOrigin(rawURL)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(prefix, "/") || len(prefix) > 2048 {
		return errors.New("API 前缀需以 / 开头，最多 2048 个字符。直连服务器请填写 /")
	}
	if prefix != "/" {
		prefix = strings.TrimSuffix(prefix, "/")
		for _, segment := range strings.Split(prefix[1:], "/") {
			if segment == "." || segment == ".." || !prefixSegment.MatchString(segment) {
				return errors.New("API 前缀的每段只能使用英文字母、数字和 ._~-，不能有空段、. 或 ..")
			}
		}
	}
	s.ServerURL, s.APIPrefix = origin, prefix
	return nil
}

// ExternalAPIBaseURL returns an empty string when the frontend should
// resolve its own API address. Validate persisted values before displaying.
func (s Settings) ExternalAPIBaseURL() string {
	if s.SetServer(s.ServerURL, s.APIPrefix) != nil || s.ServerURL == "" {
		return ""
	}
	return s.ServerURL + strings.TrimSuffix(s.APIPrefix, "/") + "/v1/external"
}
