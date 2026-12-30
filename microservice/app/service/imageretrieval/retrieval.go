package imageretrieval

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	"github.com/allotroper/floqex/microservice/library/vector"
	"github.com/google/uuid"
	"github.com/weaviate/weaviate-go-client/v4/weaviate"
	"github.com/weaviate/weaviate-go-client/v4/weaviate/fault"
	"github.com/weaviate/weaviate-go-client/v4/weaviate/filters"
	"github.com/weaviate/weaviate-go-client/v4/weaviate/graphql"
	"github.com/weaviate/weaviate/entities/models"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	imageIDProperty      = "image_id"
	imageVersionProperty = "image_version"
	profileProperty      = "embedding_profile"
)

func validID(id string) bool {
	return id != "" && len(id) <= 256 && !strings.ContainsFunc(id, unicode.IsSpace) && !strings.ContainsFunc(id, unicode.IsControl)
}

func collectionName(datasetID string) string {
	fingerprint := sha256.Sum256([]byte(datasetID))
	return "DatasetImages_" + hex.EncodeToString(fingerprint[:])
}

func objectID(datasetID, imageID, version string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("floqex-image-v1\x00"+datasetID+"\x00"+imageID+"\x00"+version)).String()
}

func serviceFailure(ctx context.Context, message string) error {
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	return status.Error(codes.Unavailable, message)
}

func missing(err error) bool {
	var detail *fault.WeaviateClientError
	return errors.As(err, &detail) && detail.StatusCode == http.StatusNotFound
}

func getImageCollection(ctx context.Context, client *weaviate.Client, name string) (*models.Class, error) {
	class, err := client.Schema().ClassGetter().WithClassName(name).Do(ctx)
	if missing(err) {
		return nil, nil
	}
	return class, err
}

func imageCollectionProperties() []*models.Property {
	properties := make([]*models.Property, 0, 3)
	for _, key := range []string{imageIDProperty, imageVersionProperty, profileProperty} {
		properties = append(properties, &models.Property{
			Name: key, DataType: []string{"text"}, Tokenization: models.PropertyTokenizationField,
		})
	}
	return properties
}

func ensureImageCollection(ctx context.Context, client *weaviate.Client, name string) error {
	class, err := getImageCollection(ctx, client, name)
	if err != nil {
		return err
	}
	if class == nil {
		class = &models.Class{
			Class: name, Vectorizer: "none", VectorIndexType: "hnsw",
			VectorIndexConfig: map[string]any{"distance": "cosine"},
			Properties:        imageCollectionProperties(),
		}
		if err := client.Schema().ClassCreator().WithClass(class).Do(ctx); err != nil {
			// Another indexer may have created it between GET and POST.
			class, err = getImageCollection(ctx, client, name)
			if err != nil || class == nil {
				return errors.New("cannot create image vector collection")
			}
		}
	}
	config, _ := class.VectorIndexConfig.(map[string]any)
	if class.Vectorizer != "none" || config["distance"] != "cosine" {
		return errors.New("unexpected image vector collection configuration")
	}
	return nil
}

func upsertImageVector(ctx context.Context, client *weaviate.Client, name, id string, props map[string]any, embedding []float32) error {
	replace := func() error {
		return client.Data().Updater().WithClassName(name).WithID(id).
			WithProperties(props).WithVector(embedding).Do(ctx)
	}
	exists, err := client.Data().Checker().WithClassName(name).WithID(id).Do(ctx)
	if err != nil {
		return err
	}
	if exists {
		if err := replace(); !missing(err) {
			return err
		}
	}
	_, err = client.Data().Creator().WithClassName(name).WithID(id).
		WithProperties(props).WithVector(embedding).Do(ctx)
	if err == nil || ctx.Err() != nil {
		return err
	}
	// A competing delivery can create the same deterministic version.
	exists, checkErr := client.Data().Checker().WithClassName(name).WithID(id).Do(ctx)
	if checkErr == nil && exists {
		return replace()
	}
	return err
}

func Index(ctx context.Context, req *dataset.IndexImageRequest) error {
	if !validID(req.GetDatasetId()) || !validID(req.GetImageId()) || !validID(req.GetVersion()) {
		return status.Error(codes.InvalidArgument, "dataset, image and version are required")
	}
	profile, err := parseProfile(req.GetProfile())
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	input, err := imageEmbeddingInput(req.GetImage())
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	client := vector.WeaviateStore.Client
	if client == nil {
		return serviceFailure(ctx, "image vector store unavailable")
	}
	embedding, err := embed(ctx, profile, input)
	if err != nil {
		return serviceFailure(ctx, err.Error())
	}
	name := collectionName(req.DatasetId)
	if err := ensureImageCollection(ctx, client, name); err != nil {
		return serviceFailure(ctx, "cannot initialize image vector collection")
	}
	props := map[string]any{imageIDProperty: req.ImageId, imageVersionProperty: req.Version, profileProperty: profile.fingerprint}
	if err := upsertImageVector(ctx, client, name, objectID(req.DatasetId, req.ImageId, req.Version), props, embedding); err != nil {
		return serviceFailure(ctx, "image vector write failed")
	}
	return nil
}

func Search(ctx context.Context, req *dataset.SearchImagesRequest) ([]*dataset.ImageHit, error) {
	if !validID(req.GetDatasetId()) || req.GetTopK() < 1 || req.GetTopK() > 100 {
		return nil, status.Error(codes.InvalidArgument, "dataset is required and top_k must be between 1 and 100")
	}
	threshold := req.GetScoreThreshold()
	if math.IsNaN(threshold) || threshold < 0 || threshold > 1 {
		return nil, status.Error(codes.InvalidArgument, "image score threshold must be between 0 and 1")
	}
	profile, err := parseProfile(req.GetProfile())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	var input embeddingInput
	switch query := req.Query.(type) {
	case *dataset.SearchImagesRequest_Text:
		input, err = textEmbeddingInput(query.Text)
	case *dataset.SearchImagesRequest_Image:
		input, err = imageEmbeddingInput(query.Image)
	default:
		err = errors.New("text or image query is required")
	}
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	client := vector.WeaviateStore.Client
	if client == nil {
		return nil, serviceFailure(ctx, "image vector store unavailable")
	}
	name := collectionName(req.DatasetId)
	class, err := getImageCollection(ctx, client, name)
	if err != nil {
		return nil, serviceFailure(ctx, "cannot read image vector collection")
	}
	if class == nil {
		return nil, nil
	}
	embedding, err := embed(ctx, profile, input)
	if err != nil {
		return nil, serviceFailure(ctx, err.Error())
	}
	where := filters.Where().WithPath([]string{profileProperty}).
		WithOperator(filters.Equal).WithValueText(profile.fingerprint)
	result, err := client.GraphQL().Get().WithClassName(name).
		WithFields(graphql.Field{Name: imageIDProperty}, graphql.Field{Name: imageVersionProperty},
			graphql.Field{Name: "_additional", Fields: []graphql.Field{{Name: "distance"}}}).
		WithNearVector(client.GraphQL().NearVectorArgBuilder().WithVector(embedding)).
		WithWhere(where).WithLimit(int(req.TopK)).Do(ctx)
	if err != nil || result == nil || len(result.Errors) > 0 {
		return nil, serviceFailure(ctx, "image vector search failed")
	}
	hits, err := parseHits(result.Data, name, threshold)
	if err != nil {
		return nil, serviceFailure(ctx, err.Error())
	}
	return hits, nil
}

func parseHits(data map[string]models.JSONObject, name string, threshold float64) ([]*dataset.ImageHit, error) {
	get, _ := data["Get"].(map[string]any)
	rows, ok := get[name].([]any)
	if !ok {
		return nil, errors.New("invalid image search response")
	}
	hits := make([]*dataset.ImageHit, 0, len(rows))
	for _, row := range rows {
		entry, _ := row.(map[string]any)
		id, _ := entry[imageIDProperty].(string)
		version, _ := entry[imageVersionProperty].(string)
		additional, _ := entry["_additional"].(map[string]any)
		distance, ok := additional["distance"].(float64)
		if !validID(id) || !validID(version) || !ok ||
			math.IsNaN(distance) || distance < -1e-6 || distance > 2+1e-6 {
			return nil, errors.New("invalid image search hit")
		}
		score := min(1.0, max(0.0, 1-distance/2))
		if score >= threshold {
			hits = append(hits, &dataset.ImageHit{ImageId: id, Version: version, Score: score})
		}
	}
	return hits, nil
}

func Delete(ctx context.Context, req *dataset.DeleteImagesRequest) error {
	if !validID(req.GetDatasetId()) ||
		((req.GetImageId() != "" || req.GetVersion() != "") && (!validID(req.GetImageId()) || !validID(req.GetVersion()))) {
		return status.Error(codes.InvalidArgument, "dataset and either both image and version or neither are required")
	}
	client := vector.WeaviateStore.Client
	if client == nil {
		return serviceFailure(ctx, "image vector store unavailable")
	}
	name := collectionName(req.DatasetId)
	var err error
	if req.ImageId == "" {
		err = client.Schema().ClassDeleter().WithClassName(name).Do(ctx)
	} else {
		err = client.Data().Deleter().WithClassName(name).
			WithID(objectID(req.DatasetId, req.ImageId, req.Version)).Do(ctx)
	}
	if err != nil && !missing(err) {
		return serviceFailure(ctx, "image vector deletion failed")
	}
	return nil
}

func Probe(ctx context.Context, req *dataset.ProbeImageEmbeddingRequest) error {
	profile, err := parseProfile(req.GetProfile())
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if _, err := embed(ctx, profile, embeddingInput{Text: "A blue square"}); err != nil {
		return serviceFailure(ctx, err.Error())
	}
	// An in-memory sample verifies image input without transmitting workspace content.
	sample := image.NewRGBA(image.Rect(0, 0, 224, 224))
	for y := range 224 {
		for x := range 224 {
			sample.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 224, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, sample); err != nil {
		return status.Error(codes.Internal, "cannot encode image embedding probe sample")
	}
	input, err := imageEmbeddingInput(&dataset.ImageBytes{MimeType: "image/png", Data: buf.Bytes()})
	if err != nil {
		return status.Error(codes.Internal, "invalid image embedding probe sample")
	}
	if _, err := embed(ctx, profile, input); err != nil {
		return serviceFailure(ctx, err.Error())
	}
	return nil
}
