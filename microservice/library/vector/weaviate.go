package vector

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/allotroper/floqex/microservice/config"
	"github.com/allotroper/floqex/microservice/library/logger"
	"github.com/weaviate/weaviate-go-client/v4/weaviate"
	"github.com/weaviate/weaviate-go-client/v4/weaviate/auth"
	"github.com/weaviate/weaviate-go-client/v4/weaviate/filters"
	"github.com/weaviate/weaviate-go-client/v4/weaviate/graphql"
	"github.com/weaviate/weaviate/entities/models"
)

type Weaviate struct {
	Client *weaviate.Client
}

var WeaviateStore Weaviate
var weaviateSchemaLocks sync.Map

const (
	weaviateSourceTextProperty = "source_text"
	weaviateSourceProperty     = "source"
	weaviateStartIndexProperty = "start_index"
	weaviateSegmentType        = "segment_type"
	weaviateKeywordsProperty   = "keywords"
	weaviateDocumentIDProperty = "document_id"
	weaviateDocumentHash       = "document_hash"
)

func boolPtr(v bool) *bool {
	return &v
}

func collectionSchemaLock(collection string) *sync.Mutex {
	lock, _ := weaviateSchemaLocks.LoadOrStore(collection, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

func requiredCollectionProperties() []*models.Property {
	return []*models.Property{
		{
			Name:            weaviateSourceTextProperty,
			DataType:        []string{"text"},
			Tokenization:    models.PropertyTokenizationWord,
			IndexFilterable: boolPtr(true),
			IndexSearchable: boolPtr(true),
		},
		{
			Name:            weaviateSourceProperty,
			DataType:        []string{"text"},
			Tokenization:    models.PropertyTokenizationField,
			IndexFilterable: boolPtr(true),
			IndexSearchable: boolPtr(true),
		},
		{
			Name:            weaviateStartIndexProperty,
			DataType:        []string{"number"},
			IndexFilterable: boolPtr(true),
		},
		{
			Name:            weaviateSegmentType,
			DataType:        []string{"text"},
			Tokenization:    models.PropertyTokenizationField,
			IndexFilterable: boolPtr(true),
			IndexSearchable: boolPtr(true),
		},
		{
			Name:            weaviateKeywordsProperty,
			DataType:        []string{"text"},
			Tokenization:    models.PropertyTokenizationWord,
			IndexFilterable: boolPtr(true),
			IndexSearchable: boolPtr(true),
		},
		{
			Name:            weaviateDocumentIDProperty,
			DataType:        []string{"text"},
			Tokenization:    models.PropertyTokenizationField,
			IndexFilterable: boolPtr(true),
			IndexSearchable: boolPtr(true),
		},
		{
			Name:            weaviateDocumentHash,
			DataType:        []string{"text"},
			Tokenization:    models.PropertyTokenizationField,
			IndexFilterable: boolPtr(true),
			IndexSearchable: boolPtr(true),
		},
	}
}

func collectionHasProperty(properties []*models.Property, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, property := range properties {
		if property == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(property.Name), name) {
			return true
		}
	}
	return false
}

func SetupWeaviate() (Weaviate, error) {
	v := config.LoadVector()
	cfg := weaviate.Config{
		Scheme:     v.WeaviateScheme,
		Host:       v.WeaviateHost,
		AuthConfig: auth.ApiKey{Value: v.WeaviateAPIKey},
	}

	var err error
	WeaviateStore.Client, err = weaviate.NewClient(cfg)
	if err != nil {
		logger.ErrorString("Weaviate", "SetupWeaviate", err.Error())
		return Weaviate{}, err
	}

	return WeaviateStore, nil
}

func (w *Weaviate) ensureCollectionProperties(collection string, required []*models.Property) error {
	class, err := w.Client.Schema().ClassGetter().
		WithClassName(collection).
		Do(context.Background())
	if err != nil {
		logger.ErrorString("Weaviate", "EnsureCollectionProperties", err.Error())
		return err
	}
	for _, property := range required {
		if property == nil || collectionHasProperty(class.Properties, property.Name) {
			continue
		}
		if err := w.Client.Schema().PropertyCreator().
			WithClassName(collection).
			WithProperty(property).
			Do(context.Background()); err != nil {
			logger.ErrorString("Weaviate", "EnsureCollectionProperties", err.Error())
			return err
		}
		class.Properties = append(class.Properties, property)
	}
	return nil
}

func (w *Weaviate) EnsureCollectionSchema(collection string, createIfMissing bool) (bool, error) {
	if w.Client == nil {
		return false, errors.New("weaviate client is nil")
	}
	collection = strings.TrimSpace(collection)
	if collection == "" {
		return false, errors.New("collection name is empty")
	}

	lock := collectionSchemaLock(collection)
	lock.Lock()
	defer lock.Unlock()

	required := requiredCollectionProperties()
	exists, err := w.Client.Schema().
		ClassExistenceChecker().
		WithClassName(collection).
		Do(context.Background())
	if err != nil {
		logger.ErrorString("Weaviate", "EnsureCollectionSchema", err.Error())
		return false, err
	}
	if !exists {
		if !createIfMissing {
			return false, nil
		}
		cls := &models.Class{
			Class:      collection,
			Vectorizer: "none",
			Properties: required,
		}
		if err := w.Client.Schema().
			ClassCreator().
			WithClass(cls).
			Do(context.Background()); err != nil {
			created, checkErr := w.Client.Schema().
				ClassExistenceChecker().
				WithClassName(collection).
				Do(context.Background())
			if checkErr != nil || !created {
				logger.ErrorString("Weaviate", "EnsureCollectionSchema", err.Error())
				return false, err
			}
		}
		exists = true
	}

	if err := w.ensureCollectionProperties(collection, required); err != nil {
		return false, err
	}
	return exists, nil
}

func (w *Weaviate) Get(collection string, vector []float32, fields []string, adds []graphql.Field, limit *int, certainty *float32, where *filters.WhereBuilder) (*models.GraphQLResponse, error) {
	contentFields := []graphql.Field{}
	for _, field := range fields {
		contentFields = append(contentFields, graphql.Field{Name: field})
	}

	_additional := graphql.Field{
		Name:   "_additional",
		Fields: adds,
	}
	contentFields = append(contentFields, _additional)

	client := w.Client.GraphQL().Get().
		WithClassName(collection).
		WithFields(contentFields...)

	nearVector := w.Client.GraphQL().NearVectorArgBuilder().WithVector(vector)
	if certainty != nil && *certainty > 0 {
		nearVector = nearVector.WithCertainty(*certainty)
	}
	client = client.WithNearVector(nearVector)

	if limit != nil {
		client = client.WithLimit(*limit)
	}
	if where != nil {
		client = client.WithWhere(where)
	}

	return client.Do(context.Background())
}

func (w *Weaviate) buildGetFields(fields []string, adds []graphql.Field) []graphql.Field {
	contentFields := make([]graphql.Field, 0, len(fields)+1)
	for _, field := range fields {
		contentFields = append(contentFields, graphql.Field{Name: field})
	}
	contentFields = append(contentFields, graphql.Field{
		Name:   "_additional",
		Fields: adds,
	})
	return contentFields
}

func (w *Weaviate) SearchBM25(collection string, bm25 *graphql.BM25ArgumentBuilder, fields []string, adds []graphql.Field, limit *int, where *filters.WhereBuilder) (*models.GraphQLResponse, error) {
	if w.Client == nil {
		return nil, errors.New("weaviate client is nil")
	}
	client := w.Client.GraphQL().Get().
		WithClassName(collection).
		WithFields(w.buildGetFields(fields, adds)...).
		WithBM25(bm25)
	if limit != nil {
		client = client.WithLimit(*limit)
	}
	if where != nil {
		client = client.WithWhere(where)
	}
	return client.Do(context.Background())
}

func (w *Weaviate) SearchHybrid(collection string, hybrid *graphql.HybridArgumentBuilder, fields []string, adds []graphql.Field, limit *int, where *filters.WhereBuilder) (*models.GraphQLResponse, error) {
	if w.Client == nil {
		return nil, errors.New("weaviate client is nil")
	}
	client := w.Client.GraphQL().Get().
		WithClassName(collection).
		WithFields(w.buildGetFields(fields, adds)...).
		WithHybrid(hybrid)
	if limit != nil {
		client = client.WithLimit(*limit)
	}
	if where != nil {
		client = client.WithWhere(where)
	}
	return client.Do(context.Background())
}

func (w *Weaviate) CreateCollection(collection string) error {
	_, err := w.EnsureCollectionSchema(collection, true)
	return err
}

func (w *Weaviate) AddDataObjects(objects []*models.Object) error {
	batchRes, err := w.Client.Batch().ObjectsBatcher().WithObjects(objects...).Do(context.Background())
	if err != nil {
		logger.ErrorString("Weaviate", "AddDataObjects", err.Error())
		return err
	}
	for _, res := range batchRes {
		if res.Result.Errors != nil {
			logger.ErrorString("Weaviate", "AddDataObjects", fmt.Sprintf("%v", res.Result.Errors.Error))
			return errors.New("batch error")
		}
	}

	return nil
}

func (w *Weaviate) DeleteDataObjects(collection string, ids []string) (err error) {
	exists, err := w.Client.Schema().
		ClassExistenceChecker().
		WithClassName(collection).
		Do(context.Background())
	if err != nil {
		logger.ErrorString("Weaviate", "DeleteDataObjects", err.Error())
		return err
	}

	if !exists {
		logger.ErrorString("Weaviate", "DeleteDataObjects", fmt.Sprintf("collection %s does not exist", collection))
		return errors.New("collection does not exist")
	}

	for _, id := range ids {
		_, err = w.Client.Batch().ObjectsBatchDeleter().
			WithClassName(collection).
			WithWhere(
				filters.Where().
					WithPath([]string{"document_id"}).
					WithOperator(filters.Equal).
					WithValueString(id),
			).
			Do(context.Background())

		if err != nil {
			logger.ErrorString("Weaviate", "DeleteDataObjects", err.Error())
			return err
		}
	}

	return nil
}

func (w *Weaviate) DeleteCollection(collection string) (err error) {
	if collection == "" {
		return errors.New("collection name is empty")
	}

	exists, err := w.Client.Schema().
		ClassExistenceChecker().
		WithClassName(collection).
		Do(context.Background())
	if err != nil {
		logger.ErrorString("Weaviate", "DeleteCollection", err.Error())
		return err
	}

	if !exists {
		logger.ErrorString("Weaviate", "DeleteCollection", fmt.Sprintf("collection %s does not exist", collection))
		return errors.New("collection does not exist")
	}

	err = w.Client.Schema().ClassDeleter().WithClassName(collection).Do(context.Background())
	if err != nil {
		logger.ErrorString("Weaviate", "DeleteCollection", err.Error())
		return err
	}
	return nil
}
