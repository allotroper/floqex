package vdb

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/logger"
	"github.com/allotroper/floqex/microservice/library/vector"

	"github.com/go-openapi/strfmt"
	"github.com/spf13/cast"
	"github.com/weaviate/weaviate-go-client/v4/weaviate/filters"
	"github.com/weaviate/weaviate-go-client/v4/weaviate/graphql"
	"github.com/weaviate/weaviate/entities/models"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

var collectionNameSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_]+`)

type WeaviateVector struct {
	store          *vector.Weaviate
	collectionName string
}

func buildCollectionClassName(dataset store.Dataset) string {
	name := strings.TrimSpace(dataset.Collection.Name)
	if name == "" {
		name = fmt.Sprintf("%s%s", store.CollectionNodePrefix, strings.TrimSpace(dataset.ID))
	}
	name = sanitizeCollectionName(name)
	if name == "" {
		name = fmt.Sprintf("%s%s", store.CollectionNodePrefix, sanitizeCollectionName(strings.TrimSpace(dataset.ID)))
	}

	return cases.Title(language.Und).String(name)
}

func sanitizeCollectionName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return collectionNameSanitizer.ReplaceAllString(name, "")
}

func NewWeaviate(dataset store.Dataset) *WeaviateVector {
	if vector.WeaviateStore.Client != nil {
		return &WeaviateVector{
			store:          &vector.WeaviateStore,
			collectionName: buildCollectionClassName(dataset),
		}
	}
	return &WeaviateVector{}
}

func (w *WeaviateVector) Create(docs []document.Document, embeddings [][]float32) error {
	err := w.createCollection()
	if err != nil {
		return err
	}

	_, err = w.AddDocuments(docs, embeddings)
	if err != nil {
		return err
	}
	return nil
}

func (w *WeaviateVector) createCollection() error {
	if err := w.ensureStore(); err != nil {
		return err
	}
	return w.store.CreateCollection(w.collectionName)
}

func (w *WeaviateVector) AddDocuments(docs []document.Document, embeddings [][]float32) (ids []string, err error) {
	if len(docs) > 0 {
		objects := make([]*models.Object, len(docs))
		for i, doc := range docs {
			id := strfmt.UUID("")
			properties := map[string]any{}
			if doc.MetaData.DocumentId != "" {
				id = strfmt.UUID(doc.MetaData.DocumentId)
				dm, _ := json.Marshal(doc.MetaData)
				_ = json.Unmarshal(dm, &properties)
			}
			properties[SourceText] = doc.PageContent

			objects[i] = &models.Object{
				Class:      w.collectionName,
				Properties: properties,
				Vector:     embeddings[i],
				ID:         id,
			}

			ids = append(ids, doc.MetaData.DocumentId)
		}
		err = w.store.AddDataObjects(objects)
		if err != nil {
			return nil, err
		}
	}

	return ids, nil
}

func (w *WeaviateVector) DeleteNodeByIds(ids []string) error {
	err := w.store.DeleteDataObjects(w.collectionName, ids)
	if err != nil {
		return err
	}
	return nil
}

func (w *WeaviateVector) Delete() error {
	err := w.store.DeleteCollection(w.collectionName)
	if err != nil {
		return err
	}
	return nil
}

func (w *WeaviateVector) ensureStore() error {
	if w.store == nil || w.store.Client == nil {
		return errors.New("weaviate client not available")
	}
	return nil
}

func (w *WeaviateVector) ensureCollectionSchema(createIfMissing bool) (bool, error) {
	if err := w.ensureStore(); err != nil {
		return false, err
	}
	return w.store.EnsureCollectionSchema(w.collectionName, createIfMissing)
}

func topKFromArgs(args map[string]interface{}, def int) int {
	if args == nil {
		return def
	}
	if v, ok := args["top_k"].(int); ok && v > 0 {
		return v
	}
	if v, ok := args["topK"].(int); ok && v > 0 {
		return v
	}
	return def
}

func minScoreFromArgs(args map[string]interface{}) float32 {
	if args == nil {
		return 0
	}
	st, ok := args["score_threshold"].(*float64)
	if !ok || st == nil {
		return 0
	}
	return cast.ToFloat32(*st)
}

func segmentTypeFromArgs(args map[string]interface{}) string {
	if args == nil {
		return ""
	}
	switch v := args["segment_type"].(type) {
	case string:
		return strings.TrimSpace(v)
	case *string:
		if v == nil {
			return ""
		}
		return strings.TrimSpace(*v)
	default:
		return ""
	}
}

func buildSegmentTypeWhere(segmentType string) *filters.WhereBuilder {
	if strings.TrimSpace(segmentType) == "" {
		return nil
	}
	return filters.Where().
		WithPath([]string{SegmentType}).
		WithOperator(filters.Equal).
		WithValueString(strings.TrimSpace(segmentType))
}

func graphQLErrors(res *models.GraphQLResponse) string {
	if res == nil || len(res.Errors) == 0 {
		return ""
	}
	errMsg := ""
	for _, e := range res.Errors {
		errMsg += e.Message + ";"
	}
	return errMsg
}

func parseWeaviateHits(res *models.GraphQLResponse, className string, minScore float32) ([]document.Document, error) {
	if res == nil || res.Data == nil || res.Data["Get"] == nil {
		return []document.Document{}, nil
	}
	get, ok := res.Data["Get"].(map[string]interface{})
	if !ok {
		return []document.Document{}, nil
	}
	raw, ok := get[className]
	if !ok || raw == nil {
		return []document.Document{}, nil
	}
	texts, ok := raw.([]interface{})
	if !ok {
		return []document.Document{}, nil
	}

	docs := make([]document.Document, 0, len(texts))
	for _, item := range texts {
		t, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		content := cast.ToString(t[SourceText])
		source := cast.ToString(t[Source])
		startIndex := cast.ToInt(t[StartIndex])
		segmentType := cast.ToString(t[SegmentType])
		docID := cast.ToString(t[DocumentId])
		docHash := cast.ToString(t[DocumentHash])
		add, _ := t["_additional"].(map[string]interface{})

		var score float32
		hasScore := false
		if add != nil {
			if d, ok := add["distance"]; ok && d != nil {
				score = cast.ToFloat32(1 - cast.ToFloat64(d))
				hasScore = true
			} else if s, ok := add["score"]; ok && s != nil {
				score = cast.ToFloat32(cast.ToFloat64(s))
				hasScore = true
			}
		}
		if minScore > 0 && hasScore && score < minScore {
			continue
		}

		doc := document.Document{
			PageContent: content,
			MetaData: document.MetaData{
				Source:       source,
				StartIndex:   startIndex,
				SegmentType:  segmentType,
				DocumentId:   docID,
				DocumentHash: docHash,
			},
		}
		if hasScore && score > 0 {
			doc.MetaData.Score = &score
		}
		docs = append(docs, doc)
	}

	sort.Slice(docs, func(i, j int) bool {
		if docs[i].MetaData.Score == nil || docs[j].MetaData.Score == nil {
			return false
		}
		return *docs[i].MetaData.Score > *docs[j].MetaData.Score
	})
	return docs, nil
}

func (w *WeaviateVector) SearchByVector(vector []float32, args map[string]interface{}) ([]document.Document, error) {
	exists, err := w.ensureCollectionSchema(false)
	if err != nil {
		return nil, err
	}
	if !exists {
		return []document.Document{}, nil
	}
	topK := topKFromArgs(args, 4)
	minScore := minScoreFromArgs(args)
	var certainty *float32
	if minScore > 0 {
		certainty = &minScore
	}
	where := buildSegmentTypeWhere(segmentTypeFromArgs(args))

	res, err := w.store.Get(w.collectionName, vector, []string{SourceText, Source, StartIndex, SegmentType, DocumentId, DocumentHash},
		[]graphql.Field{
			{Name: "distance"},
			{Name: "vector"},
		}, &topK, certainty, where)

	if err != nil {
		logger.ErrorString("Weaviate", "SearchByVector", fmt.Sprintf("Error: %v", err))
		return nil, err
	}
	if msg := graphQLErrors(res); msg != "" {
		logger.ErrorString("Weaviate", "SearchByVector", fmt.Sprintf("Error: %s", msg))
		return nil, fmt.Errorf("weaviate search error: %s", msg)
	}
	return parseWeaviateHits(res, w.collectionName, minScore)
}

func (w *WeaviateVector) SearchByBM25(query string, args map[string]interface{}) ([]document.Document, error) {
	exists, err := w.ensureCollectionSchema(false)
	if err != nil {
		return nil, err
	}
	if !exists {
		return []document.Document{}, nil
	}
	topK := topKFromArgs(args, 4)
	minScore := minScoreFromArgs(args)
	where := buildSegmentTypeWhere(segmentTypeFromArgs(args))

	bm25 := (&graphql.BM25ArgumentBuilder{}).WithQuery(query).WithProperties(SourceText, Keywords)
	res, err := w.store.SearchBM25(w.collectionName, bm25,
		[]string{SourceText, Source, StartIndex, SegmentType, DocumentId, DocumentHash},
		[]graphql.Field{{Name: "score"}},
		&topK,
		where)
	if err != nil {
		logger.ErrorString("Weaviate", "SearchByBM25", fmt.Sprintf("Error: %v", err))
		return nil, err
	}
	if msg := graphQLErrors(res); msg != "" {
		logger.ErrorString("Weaviate", "SearchByBM25", fmt.Sprintf("Error: %s", msg))
		return nil, fmt.Errorf("weaviate search error: %s", msg)
	}
	return parseWeaviateHits(res, w.collectionName, minScore)
}

func alphaFromArgs(args map[string]interface{}) float32 {
	if args == nil {
		return 0.5
	}
	if a, ok := args["alpha"].(float32); ok {
		return a
	}
	if a, ok := args["alpha"].(float64); ok {
		return float32(a)
	}
	return 0.5
}

func (w *WeaviateVector) SearchByHybrid(query string, vector []float32, args map[string]interface{}) ([]document.Document, error) {
	exists, err := w.ensureCollectionSchema(false)
	if err != nil {
		return nil, err
	}
	if !exists {
		return []document.Document{}, nil
	}
	topK := topKFromArgs(args, 4)
	minScore := minScoreFromArgs(args)
	alpha := alphaFromArgs(args)
	where := buildSegmentTypeWhere(segmentTypeFromArgs(args))
	hybrid := (&graphql.HybridArgumentBuilder{}).
		WithQuery(query).
		WithAlpha(alpha).
		WithVector(vector)
	res, err := w.store.SearchHybrid(
		w.collectionName,
		hybrid,
		[]string{SourceText, Source, StartIndex, SegmentType, DocumentId, DocumentHash},
		[]graphql.Field{
			{Name: "score"},
			{Name: "distance"},
		},
		&topK,
		where,
	)
	if err != nil {
		logger.ErrorString("Weaviate", "SearchByHybrid", fmt.Sprintf("Error: %v", err))
		return nil, err
	}
	if msg := graphQLErrors(res); msg != "" {
		logger.ErrorString("Weaviate", "SearchByHybrid", fmt.Sprintf("Error: %s", msg))
		return nil, fmt.Errorf("weaviate search error: %s", msg)
	}
	return parseWeaviateHits(res, w.collectionName, minScore)
}
