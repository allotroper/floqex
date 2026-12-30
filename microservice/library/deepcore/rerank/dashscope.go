package rerank

import "github.com/allotroper/floqex/microservice/library/deepcore/model_provider/dashscope"

func NewDashScopeClient(host, secret string) (*Client, error) {
	endpoint, err := dashscope.TextRerankEndpoint(host)
	if err != nil {
		return nil, err
	}
	client := NewClient(endpoint, secret)
	client.nativeDashScope = true
	return client, nil
}

type dashScopeInput struct {
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
}

type dashScopeParameters struct {
	TopN            int  `json:"top_n"`
	ReturnDocuments bool `json:"return_documents"`
}

func dashScopeRequest(req request) any {
	return struct {
		Model      string              `json:"model"`
		Input      dashScopeInput      `json:"input"`
		Parameters dashScopeParameters `json:"parameters"`
	}{
		Model:      req.Model,
		Input:      dashScopeInput{Query: req.Query, Documents: req.Documents},
		Parameters: dashScopeParameters{TopN: req.TopN},
	}
}
