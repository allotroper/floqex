package rerank

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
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

type result struct {
	Index          *int     `json:"index"`
	RelevanceScore *float32 `json:"relevance_score"`
}

type response struct {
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
		return nil, fmt.Errorf("rerank request failed: HTTP %d", resp.StatusCode)
	}

	var rerankResp response
	if err = json.NewDecoder(resp.Body).Decode(&rerankResp); err != nil {
		return nil, err
	}

	results := rerankResp.Results
	if results == nil {
		results = rerankResp.Output.Results
	}
	if results == nil {
		return nil, errors.New("rerank response missing results")
	}

	ranked := make([]document.Document, 0, len(results))
	for _, item := range results {
		if item.Index == nil || *item.Index < 0 || *item.Index >= len(docs) || item.RelevanceScore == nil {
			return nil, errors.New("rerank result has an invalid index or relevance score")
		}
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
