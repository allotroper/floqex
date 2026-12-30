package store

import (
	"encoding/json"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base/tokenizers"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

const IndexingMethodExpensive = "expensive"

const CollectionTypeDataset = "dataset"

const CollectionNodePrefix = "vector_collection_node_"

type DatasetDocumentStore struct {
	Dataset  `json:"dataset"`
	Document `json:"document"`
	UserId   string `json:"user_id"`
}

type Collection struct {
	Name string `json:"name"`
}

type Dataset struct {
	ID                   string                    `json:"id"`
	IndexingMethod       string                    `json:"indexing_method"`
	RetrievalMethod      knowledge.RetrievalMethod `json:"retrieval_method"`
	Provider             string                    `json:"provider"`
	Model                string                    `json:"model"`
	ProviderHost         string                    `json:"provider_host,omitempty"`
	ProviderSecret       string                    `json:"provider_secret,omitempty"`
	RerankProvider       string                    `json:"rerank_provider,omitempty"`
	RerankProviderHost   string                    `json:"rerank_provider_host,omitempty"`
	RerankProviderSecret string                    `json:"rerank_provider_secret,omitempty"`
	Collection           Collection                `json:"collection"`
}

type ProcessRule struct {
	ID   string                `json:"id"`
	Rule knowledge.ProcessRule `json:"rule"`
}

type Document struct {
	ID          string               `json:"id"`
	DataSource  knowledge.DataSource `json:"data_source"`
	UploadFile  extractor.UploadFile `json:"upload_file"`
	ProcessRule ProcessRule          `json:"process_rule"`
}

type Segment struct {
	WorkspaceId string `json:"workspace_id"`
	UserId      string `json:"user_id"`
	DatasetId   string `json:"dataset_id"`
	DocumentId  string `json:"document_id"`

	Content   string `json:"content"`
	Position  int    `json:"position"`
	WordCount int    `json:"word_count"`
	Tokens    int    `json:"tokens"`

	Keywords      json.RawMessage `json:"keywords"`
	IndexNodeId   string          `json:"index_node_id"`
	IndexNodeHash string          `json:"index_node_hash"`

	Enable bool `json:"enable"`
}

func (s *DatasetDocumentStore) DocumentNodeToSegment(docs []document.Document) []Segment {
	var embeddingEntity *model.Entity
	if s.Dataset.IndexingMethod == IndexingMethodExpensive {
		if s.Dataset.Provider != "" && s.Dataset.Model != "" {
			var err error
			embeddingEntity, err = model.NewEntity(s.Dataset.Provider, s.Dataset.Model, constant.TextEmbedding)
			if err != nil {
				return nil
			}
		} else {
			embeddingEntity = model.NewDefaultEntity(constant.TextEmbedding)
		}
	}

	var position, tokens int
	segments := []Segment{}
	position = 0
	for _, doc := range docs {
		tokens = 0
		position += 1

		if embeddingEntity != nil {
			pageContent := doc.PageContent
			tokens = tokenizers.GetNumTokensByModel(s.Dataset.Model, pageContent)
		}

		segments = append(segments, Segment{
			WorkspaceId: s.Dataset.ID,
			UserId:      s.UserId,
			DatasetId:   s.Dataset.ID,
			DocumentId:  s.Document.ID,

			Content:   doc.PageContent,
			Position:  position,
			WordCount: utf8.RuneCountInString(doc.PageContent),
			Tokens:    tokens,

			IndexNodeId:   doc.MetaData.DocumentId,
			IndexNodeHash: doc.MetaData.DocumentHash,

			Enable: false,
		})
	}

	return segments
}
