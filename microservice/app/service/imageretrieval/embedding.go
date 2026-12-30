package imageretrieval

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/dashscope"
)

const (
	maxImageBytes             = 5 * 1024 * 1024
	maxEmbeddingResponseBytes = 1024 * 1024
)

type embeddingProfile struct {
	endpoint    string
	secret      string
	model       string
	dimension   int
	fingerprint string
}

func parseProfile(profile *dataset.ImageEmbeddingProfile) (embeddingProfile, error) {
	if profile == nil {
		return embeddingProfile{}, errors.New("image embedding profile is required")
	}
	endpoint, err := dashscope.MultimodalEmbeddingEndpoint(profile.Host)
	if err != nil {
		return embeddingProfile{}, errors.New("invalid image embedding host")
	}

	model, secret := strings.TrimSpace(profile.Model), strings.TrimSpace(profile.SecretKey)
	if model == "" || len(model) > 256 || strings.ContainsFunc(model, unicode.IsSpace) ||
		strings.ContainsFunc(model, unicode.IsControl) || strings.ContainsFunc(secret, unicode.IsControl) {
		return embeddingProfile{}, errors.New("invalid image embedding model or credential")
	}
	dimension := int(profile.Dimension)
	if dimension < 1 || dimension > 4096 {
		return embeddingProfile{}, errors.New("invalid image embedding dimension")
	}
	if model == "qwen3-vl-embedding" {
		switch dimension {
		case 256, 512, 768, 1024, 1536, 2048, 2560:
		default:
			return embeddingProfile{}, errors.New("unsupported qwen3-vl-embedding dimension")
		}
	}
	fingerprint := sha256.Sum256(fmt.Appendf(nil, "dashscope-native-v1\x00%s\x00%s\x00%d", endpoint, model, dimension))
	return embeddingProfile{
		endpoint: endpoint, secret: secret, model: model, dimension: dimension,
		fingerprint: hex.EncodeToString(fingerprint[:]),
	}, nil
}

type embeddingInput struct {
	Text  string `json:"text,omitempty"`
	Image string `json:"image,omitempty"`
}

func textEmbeddingInput(text string) (embeddingInput, error) {
	text = strings.TrimSpace(text)
	if text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 4096 {
		return embeddingInput{}, errors.New("invalid image search text")
	}
	return embeddingInput{Text: text}, nil
}

func imageEmbeddingInput(image *dataset.ImageBytes) (embeddingInput, error) {
	data, mime := image.GetData(), image.GetMimeType()
	if len(data) == 0 || len(data) > maxImageBytes {
		return embeddingInput{}, errors.New("invalid image size")
	}
	switch mime {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return embeddingInput{}, errors.New("unsupported image format")
	}
	if http.DetectContentType(data) != mime {
		return embeddingInput{}, errors.New("image body and MIME type do not match")
	}
	return embeddingInput{Image: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}, nil
}

type embeddingRequest struct {
	Model string `json:"model"`
	Input struct {
		Contents []embeddingInput `json:"contents"`
	} `json:"input"`
	Parameters struct {
		Dimension    int  `json:"dimension"`
		EnableFusion bool `json:"enable_fusion"`
	} `json:"parameters"`
}

type embeddingResponse struct {
	Code   string `json:"code"`
	Output struct {
		Embeddings []struct {
			Index     *int       `json:"index"`
			Type      string     `json:"type"`
			Embedding []*float32 `json:"embedding"`
		} `json:"embeddings"`
	} `json:"output"`
}

var embeddingHTTPClient = &http.Client{
	Timeout: 60 * time.Second,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func embed(ctx context.Context, profile embeddingProfile, input embeddingInput) ([]float32, error) {
	payload := embeddingRequest{Model: profile.model}
	payload.Input.Contents = []embeddingInput{input}
	payload.Parameters.Dimension = profile.dimension
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("cannot encode image embedding request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, profile.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("cannot build image embedding request")
	}
	req.Header.Set("Content-Type", "application/json")
	if profile.secret != "" {
		req.Header.Set("Authorization", "Bearer "+profile.secret)
	}
	resp, err := embeddingHTTPClient.Do(req)
	if err != nil {
		return nil, errors.New("image embedding request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image embedding HTTP %d", resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxEmbeddingResponseBytes+1))
	var result embeddingResponse
	if err != nil || len(body) > maxEmbeddingResponseBytes || json.Unmarshal(body, &result) != nil ||
		result.Code != "" || len(result.Output.Embeddings) != 1 {
		return nil, errors.New("invalid image embedding response")
	}
	entry := result.Output.Embeddings[0]
	expectedType := "text"
	if input.Image != "" {
		expectedType = "image"
	}
	if entry.Index == nil || *entry.Index != 0 || (entry.Type != expectedType && entry.Type != "vl") ||
		len(entry.Embedding) != profile.dimension {
		return nil, errors.New("invalid image embedding result")
	}
	vector := make([]float32, len(entry.Embedding))
	nonzero := false
	for index, value := range entry.Embedding {
		if value == nil || math.IsNaN(float64(*value)) || math.IsInf(float64(*value), 0) {
			return nil, errors.New("non-finite image embedding vector")
		}
		vector[index] = *value
		nonzero = nonzero || *value != 0
	}
	if !nonzero {
		return nil, errors.New("zero image embedding vector")
	}
	return vector, nil
}
