// Package dashscope resolves DashScope's compatible and native API routes.
package dashscope

import (
	"errors"
	"net/url"
	"strings"
)

const (
	compatiblePath     = "/compatible-mode/v1"
	imageEmbeddingPath = "/api/v1/services/embeddings/multimodal-embedding/multimodal-embedding"
	rerankPath         = "/api/v1/services/rerank/text-rerank/text-rerank"
)

func endpoint(host string, route string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(host))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid DashScope base address")
	}
	path := strings.TrimRight(u.Path, "/")
	for _, suffix := range []string{compatiblePath, imageEmbeddingPath, rerankPath, "/api/v1", "/v1"} {
		if strings.HasSuffix(path, suffix) {
			path = strings.TrimSuffix(path, suffix)
			break
		}
	}
	u.Path, u.RawPath = path+route, ""
	return u.String(), nil
}

func CompatibleBase(host string) (string, error) {
	return endpoint(host, compatiblePath)
}

func TextRerankEndpoint(host string) (string, error) {
	return endpoint(host, rerankPath)
}

func MultimodalEmbeddingEndpoint(host string) (string, error) {
	return endpoint(host, imageEmbeddingPath)
}
