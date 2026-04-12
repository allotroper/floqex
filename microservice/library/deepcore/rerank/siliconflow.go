package rerank

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/allotroper/floqex/microservice/library/deepcore/document"
)

const defaultRerankHost = "https://api.siliconflow.cn/v1"

type Client struct {
	Host       string
	SecretKey  string
	HTTPClient *http.Client
}

type request struct {
	Model           string   `json:"model"`
	Query           string   `json:"query"`
	Documents       []string `json:"documents"`
	TopN            int      `json:"top_n,omitempty"`
	ReturnDocuments bool     `json:"return_documents,omitempty"`
}

type response struct {
	Results []struct {
		Index          int     `json:"index"`
		RelevanceScore float64 `json:"relevance_score"`
	} `json:"results"`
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
			Timeout: 20 * time.Second,
		},
	}
}

func (c *Client) RerankDocuments(query string, docs []document.Document, model string, topN int) ([]document.Document, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("query is required")
	}
	if strings.TrimSpace(model) == "" {
		return nil, errors.New("rerank model is required")
	}
	if strings.TrimSpace(c.SecretKey) == "" {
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
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPost, c.Host+"/rerank", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.SecretKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("rerank request failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	var rerankResp response
	if err = json.NewDecoder(resp.Body).Decode(&rerankResp); err != nil {
		return nil, err
	}

	ranked := make([]document.Document, 0, len(rerankResp.Results))
	for _, item := range rerankResp.Results {
		if item.Index < 0 || item.Index >= len(docs) {
			continue
		}
		doc := docs[item.Index]
		score := float32(item.RelevanceScore)
		doc.MetaData.Score = &score
		ranked = append(ranked, doc)
	}
	if len(ranked) == 0 {
		return docs, nil
	}
	return ranked, nil
}
