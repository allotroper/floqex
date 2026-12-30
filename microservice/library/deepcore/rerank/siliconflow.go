package rerank

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/allotroper/floqex/microservice/library/deepcore/document"
)

const defaultRerankHost = "https://api.siliconflow.cn/v1"

type Client struct {
	Host            string
	SecretKey       string
	HTTPClient      *http.Client
	nativeDashScope bool
}

type request struct {
	Model           string   `json:"model"`
	Query           string   `json:"query"`
	Documents       []string `json:"documents"`
	TopN            int      `json:"top_n,omitempty"`
	ReturnDocuments bool     `json:"return_documents,omitempty"`
}

type result struct {
	Index          *int     `json:"index"`
	RelevanceScore *float32 `json:"relevance_score"`
}

type response struct {
	Code    string   `json:"code"`
	Results []result `json:"results"`
	Output  struct {
		Results []result `json:"results"`
	} `json:"output"`
}

func NewClient(host, secretKey string) *Client {
	h := strings.TrimSpace(host)
	if h == "" {
		h = defaultRerankHost
	}
	return &Client{
		Host:      strings.TrimRight(h, "/"),
		SecretKey: strings.TrimSpace(secretKey),
		HTTPClient: &http.Client{
			Timeout:       20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (c *Client) RerankDocuments(query string, docs []document.Document, model string, topN int) ([]document.Document, error) {
	return c.RerankDocumentsContext(context.Background(), query, docs, model, topN)
}

func (c *Client) RerankDocumentsContext(ctx context.Context, query string, docs []document.Document, model string, topN int) ([]document.Document, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("query is required")
	}
	if strings.TrimSpace(model) == "" {
		return nil, errors.New("rerank model is required")
	}
	if strings.TrimSpace(c.SecretKey) == "" || strings.ContainsAny(c.SecretKey, "\r\n") {
		return nil, errors.New("rerank secret key is required")
	}
	if len(docs) == 0 {
		return docs, nil
	}

	inputDocs := make([]string, 0, len(docs))
	for _, d := range docs {
		inputDocs = append(inputDocs, d.PageContent)
	}

	if topN <= 0 || topN > len(docs) {
		topN = len(docs)
	}

	reqBody := request{
		Model:           model,
		Query:           query,
		Documents:       inputDocs,
		TopN:            topN,
		ReturnDocuments: false,
	}
	var (
		payload  any = reqBody
		endpoint     = c.Host + "/rerank"
	)
	if c.nativeDashScope {
		endpoint = c.Host
		payload = dashScopeRequest(reqBody)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.SecretKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("rerank request failed")
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("rerank request failed: HTTP %d", resp.StatusCode)
	}

	var rerankResp response
	const maxResponseBytes = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(raw) > maxResponseBytes || json.Unmarshal(raw, &rerankResp) != nil || rerankResp.Code != "" {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("invalid rerank response")
	}

	results := rerankResp.Results
	if results == nil {
		results = rerankResp.Output.Results
	}
	if results == nil {
		return nil, errors.New("rerank response missing results")
	}

	ranked := make([]document.Document, 0, len(results))
	seen := make(map[int]bool, len(results))
	for _, item := range results {
		if item.Index == nil || *item.Index < 0 || *item.Index >= len(docs) || item.RelevanceScore == nil ||
			seen[*item.Index] || math.IsNaN(float64(*item.RelevanceScore)) || math.IsInf(float64(*item.RelevanceScore), 0) {
			return nil, errors.New("rerank result has an invalid index or relevance score")
		}
		seen[*item.Index] = true
		doc := docs[*item.Index]
		doc.MetaData.Score = item.RelevanceScore
		ranked = append(ranked, doc)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		return *ranked[i].MetaData.Score > *ranked[j].MetaData.Score
	})
	if len(ranked) > topN {
		ranked = ranked[:topN]
	}
	return ranked, nil
}
