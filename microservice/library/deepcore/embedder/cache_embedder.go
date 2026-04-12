package embedder

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/allotroper/floqex/microservice/app/define"
	"github.com/allotroper/floqex/microservice/app/rpc/pb/client/callback"
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider"
	"github.com/allotroper/floqex/microservice/library/hash"
	"github.com/allotroper/floqex/microservice/library/logger"
	"google.golang.org/grpc"
)

type CacheEmbedder struct {
	model    *model.Entity
	client   *grpc.ClientConn
	callback *callback.CallbackServiceClient
}

func (c *CacheEmbedder) initCallback() {
	if c.client == nil {
		panic("cache embedder callback client is nil")
	}
	cb := callback.NewCallbackServiceClient(c.client)
	c.callback = &cb
}

func (c *CacheEmbedder) EmbedText(text string) (embed []float32, options map[string]interface{}, err error) {
	if c.model.Provider == nil || c.model.Model == "" || c.model.ModelType != model.TextEmbedding {
		return nil, nil, errors.New("not text-embedding model")
	}

	if c.callback == nil {
		c.initCallback()
	}

	options = map[string]interface{}{
		"saved": false,
	}

	response, err := (*c.callback).GetTextCacheEmbedding(context.Background(), &callback.GetTextCacheEmbeddingRequest{
		Hash:     hash.TextHash(text),
		Model:    c.model.Model,
		Provider: model_provider.ProviderToName(c.model.Provider),
	})

	if err == nil && response.Status == define.ResponseStatusSuccess {
		var resp struct {
			Embedding string `json:"embedding"`
		}
		err = json.Unmarshal([]byte(response.Data), &resp)
		if err == nil && len(resp.Embedding) > 0 {
			_ = json.Unmarshal([]byte(resp.Embedding), &embed)
			options["saved"] = true
		}
	}

	if embed == nil {
		embed, err = c.model.Provider.TextEmbedding(text)
		if err != nil {
			logger.ErrorString("CacheEmbedder", "EmbedText", err.Error())
			return nil, nil, err
		}
	}

	return
}

func (c *CacheEmbedder) EmbedTexts(texts []string) ([][]float32, error) {
	if c.model.Provider == nil || c.model.Model == "" || c.model.ModelType != model.TextEmbedding {
		return nil, errors.New("not text-embedding model")
	}

	if c.callback == nil {
		c.initCallback()
	}

	embedSaveIndices := map[string][]float32{}
	var embeds [][]float32
	for _, text := range texts {
		embed, options, err := c.EmbedText(text)
		if err != nil {
			return nil, err
		}
		embeds = append(embeds, embed)

		if !options["saved"].(bool) {
			embedSaveIndices[hash.TextHash(text)] = embed
		}
	}

	if len(embedSaveIndices) > 0 && c.callback != nil {
		embedSaveIndicesData, _ := json.Marshal(embedSaveIndices)
		_, err := (*c.callback).SaveTextCacheEmbeddings(context.Background(), &callback.SaveTextCacheEmbeddingsRequest{
			EmbedSaveIndices: string(embedSaveIndicesData),
			Model:            c.model.Model,
			Provider:         model_provider.ProviderToName(c.model.Provider),
		})
		if err != nil {
			return nil, err
		}
	}

	return embeds, nil
}
