package store

import (
	"encoding/json"
	"strings"

	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/extractor"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base/tokenizers"
	"github.com/allotroper/floqex/microservice/library/jieba"
	"github.com/yanyiwu/gojieba"
)

const IndexingMethodExpensive = "expensive"

const CollectionTypeDataset = "dataset"

const CollectionNodePrefix = "vector_collection_node_"
const CollectionLockPrefix = "vector_collection_lock_"

type DatasetDocumentStore struct {
	Dataset  Dataset  `json:"dataset"`
	Document Document `json:"document"`
	UserId   string   `json:"user_id"`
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

type Collection struct {
	Name string `json:"name"`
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
	WorkSpaceId string `json:"workspace_id"`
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
			embeddingEntity = model.NewEntity(s.Dataset.Provider, s.Dataset.Model, model.TextEmbedding)
		} else {
			embeddingEntity = model.NewDefaultEntity(model.TextEmbedding)
		}
	}

	var position, tokens int
	segments := []Segment{}
	position = 0

	jb := gojieba.NewJieba()
	defer jb.Free()

	for i := range docs {
		doc := &docs[i]
		tokens = 0
		position += 1

		if embeddingEntity != nil {
			tokens = tokenizers.GetNumTokensByModel(s.Dataset.Model, doc.PageContent)
		}

		keywords := jb.Extract(jieba.RemoveStrNoiseWords(doc.PageContent), 5)
		kdata, _ := json.Marshal(keywords)
		if len(keywords) > 0 {
			doc.MetaData.Keywords = strings.Join(keywords, "/")
		}

		segments = append(segments, Segment{
			UserId:     s.UserId,
			DatasetId:  s.Dataset.ID,
			DocumentId: s.Document.ID,

			Content:   doc.PageContent,
			Position:  position,
			WordCount: len(doc.PageContent),
			Tokens:    tokens,

			Keywords:      kdata,
			IndexNodeId:   doc.MetaData.DocumentId,
			IndexNodeHash: doc.MetaData.DocumentHash,

			Enable: false,
		})
	}

	return segments
}
