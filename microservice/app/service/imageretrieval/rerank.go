package imageretrieval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"net/http"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/dashscope"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type multimodalRerankRequest struct {
	Model string `json:"model"`
	Input struct {
		Query     embeddingInput   `json:"query"`
		Documents []embeddingInput `json:"documents"`
	} `json:"input"`
	Parameters struct {
		TopN            int  `json:"top_n"`
		ReturnDocuments bool `json:"return_documents"`
	} `json:"parameters"`
}

type multimodalRerankResponse struct {
	Code   string `json:"code"`
	Output struct {
		Results []struct {
			Index          *int     `json:"index"`
			RelevanceScore *float64 `json:"relevance_score"`
		} `json:"results"`
	} `json:"output"`
}

func parseRerankEndpoint(profile *dataset.MultimodalRerankProfile) (string, error) {
	model, secret := strings.TrimSpace(profile.GetModel()), strings.TrimSpace(profile.GetSecretKey())
	if model == "" || len(model) > 256 || strings.ContainsFunc(model, unicode.IsSpace) || strings.ContainsFunc(model, unicode.IsControl) ||
		secret == "" || strings.ContainsFunc(secret, unicode.IsControl) {
		return "", errors.New("invalid multimodal rerank model or credential")
	}
	return dashscope.TextRerankEndpoint(profile.GetHost())
}

func rerank(ctx context.Context, profile *dataset.MultimodalRerankProfile, endpoint string, query embeddingInput, documents []embeddingInput) error {
	payload := multimodalRerankRequest{Model: strings.TrimSpace(profile.GetModel())}
	payload.Input.Query, payload.Input.Documents = query, documents
	payload.Parameters.TopN = len(documents)
	body, err := json.Marshal(payload)
	if err != nil {
		return errors.New("cannot encode multimodal rerank request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("cannot build multimodal rerank request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(profile.GetSecretKey()))
	resp, err := embeddingHTTPClient.Do(req)
	if err != nil {
		return errors.New("multimodal rerank request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("multimodal rerank HTTP %d", resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxEmbeddingResponseBytes+1))
	var result multimodalRerankResponse
	if err != nil || len(body) > maxEmbeddingResponseBytes || json.Unmarshal(body, &result) != nil ||
		result.Code != "" || len(result.Output.Results) != len(documents) {
		return errors.New("invalid multimodal rerank response")
	}
	seen := make([]bool, len(documents))
	for _, row := range result.Output.Results {
		if row.Index == nil || *row.Index < 0 || *row.Index >= len(documents) || seen[*row.Index] ||
			row.RelevanceScore == nil || math.IsNaN(*row.RelevanceScore) || *row.RelevanceScore < 0 || *row.RelevanceScore > 1 {
			return errors.New("invalid multimodal rerank result")
		}
		seen[*row.Index] = true
	}
	return nil
}

// ProbeMultimodalRerank sends a generated image candidate to verify that the
// configured model accepts image input. No customer files are used.
func ProbeMultimodalRerank(ctx context.Context, profile *dataset.MultimodalRerankProfile) error {
	endpoint, err := parseRerankEndpoint(profile)
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	graphic := image.NewUniform(color.NRGBA{R: 255, A: 255})
	canvas := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(canvas, canvas.Bounds(), graphic, image.Point{}, draw.Src)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, canvas); err != nil {
		return serviceFailure(ctx, "cannot create multimodal rerank probe image")
	}
	candidate, err := imageEmbeddingInput(&dataset.ImageBytes{MimeType: "image/png", Data: encoded.Bytes()})
	if err != nil {
		return serviceFailure(ctx, "cannot prepare multimodal rerank probe image")
	}
	query := embeddingInput{Text: "A red square"}
	documents := []embeddingInput{candidate, {Text: "A blue circle"}}
	if err := rerank(ctx, profile, endpoint, query, documents); err != nil {
		return serviceFailure(ctx, err.Error())
	}
	return nil
}
