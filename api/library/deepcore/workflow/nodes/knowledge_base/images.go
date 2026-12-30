package knowledge_base

import (
	"context"
	"errors"
	"math"
	"strings"

	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

func (node *Node) SearchesImages() bool { return node.DatasetType == "image" }

func (node *Node) DeclaredOutputs() *base.Outputs {
	if !node.SearchesImages() {
		return node.Outputs
	}
	return &base.Outputs{Data: []base.Output{
		{Name: "image_results", Type: constant.ParameterTypeArray},
		{Name: "images", Type: constant.ParameterTypeArray},
	}}
}

func (node *Node) imageSearchOptions() (int, *float64, error) {
	topK := dataset.DefaultImageSearchTopK
	settings := node.RetrievalMethod
	if settings == nil {
		return topK, nil, nil
	}
	if settings.TopK != 0 {
		topK = settings.TopK
	}
	if topK < 1 || topK > dataset.MaxImageSearchTopK {
		return 0, nil, errors.New("图片检索的 Top K 超出范围")
	}
	if settings.ScoreThresholdEnable {
		threshold := settings.ScoreThreshold
		if threshold == nil || math.IsNaN(*threshold) || *threshold < 0 || *threshold > 1 {
			return 0, nil, errors.New("图片检索的分数阈值必须在 0 到 1 之间")
		}
		return topK, threshold, nil
	}
	return topK, nil, nil
}

func (node *Node) ValidateImageSearch() error {
	if node.DatasetType != "" && node.DatasetType != "document" && !node.SearchesImages() {
		return errors.New("知识库类型无效")
	}
	if !node.SearchesImages() {
		if node.ImageQuerySource != nil || node.ImageQueryMode != "" {
			return errors.New("图片检索模式只适用于图片知识库")
		}
		return nil
	}
	switch node.ImageQueryMode {
	case "", "text":
		if node.ImageQuerySource != nil {
			return errors.New("文字搜图不能绑定图片查询来源")
		}
	case "image":
		if node.ImageQuerySource == nil {
			return errors.New("请选择图片查询来源")
		}
	default:
		return errors.New("图片检索的查询模式无效")
	}
	if strings.TrimSpace(node.DatabaseID) == "" {
		return errors.New("请选择图片知识库")
	}
	_, _, err := node.imageSearchOptions()
	return err
}

func (node *Node) ValidateImagePrompt() error {
	topK, _, err := node.imageSearchOptions()
	if err != nil {
		return err
	}
	if topK > attachments.MaxImages {
		return errors.New("提示词引用图片检索结果时，请将知识库节点的 Top K 设置为 4 或更小")
	}
	return nil
}

func (node *Node) queryImage(ctx context.Context) (*datasetpb.ImageBytes, error) {
	var images []*pb.ImageInput
	var err error
	if node.ImageAccess != nil {
		var selected []attachments.ImageInfo
		selected, err = node.ImageAccess.List(ctx, 0)
		if err == nil && len(selected) == 1 {
			images, err = node.ImageAccess.Load(ctx, selected)
		}
	} else if node.LoadQueryImages != nil {
		images, err = node.LoadQueryImages(ctx)
	}
	if err != nil {
		return nil, err
	}
	if len(images) != 1 || images[0] == nil {
		return nil, errors.New("请通过选定的文件参数上传一张查询图片")
	}
	return &datasetpb.ImageBytes{MimeType: images[0].MimeType, Data: images[0].Data}, nil
}

func (node *Node) runImageSearch(ctx context.Context, out *base.Outputs) base.FinalResult {
	topK, threshold, err := node.imageSearchOptions()
	if err != nil {
		return nodeutils.FailField(node.Inputs, out, "retrieval_method", err.Error())
	}
	var query string
	var image *datasetpb.ImageBytes
	if node.ImageQueryMode == "image" {
		image, err = node.queryImage(ctx)
		if err != nil {
			return nodeutils.FailField(node.Inputs, out, "image_query_source", err.Error())
		}
	} else {
		query = strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "query"))
		if query == "" {
			return nodeutils.FailField(node.Inputs, out, "inputs.query", "请输入图片的文字描述")
		}
	}
	hits, err := dataset.SearchImages(ctx, node.WorkspaceID, node.DatabaseID, query, image, topK, threshold)
	if err != nil {
		return nodeutils.FailFromError(node.Inputs, out, err)
	}

	matches := make([]any, 0, len(hits))
	for _, hit := range hits {
		matches = append(matches, map[string]any{
			"id":         hit.Image.ID,
			"dataset_id": node.DatabaseID,
			"name":       hit.Image.Name,
			"mime_type":  hit.Image.MIMEType,
			"score":      hit.Score,
		})
	}

	workspaceID, datasetID := node.WorkspaceID, node.DatabaseID
	node.selectionMu.Lock()
	node.selectedImages = func(ctx context.Context) ([]*pb.ImageInput, error) {
		return loadSearchImages(ctx, workspaceID, datasetID, hits)
	}
	node.selectionMu.Unlock()

	out = node.DeclaredOutputs()
	for i := range out.Data {
		var value any = matches
		nodeutils.SetOutputValue(&out.Data[i], value)
	}
	return base.FinalResult{Status: base.RunStatusSuccess, Inputs: node.Inputs, Outputs: out}
}

// SelectedImages only resolves successful hits captured by a validated, static model prompt.
func (node *Node) SelectedImages(ctx context.Context) ([]*pb.ImageInput, error) {
	node.selectionMu.RLock()
	load := node.selectedImages
	node.selectionMu.RUnlock()
	if load == nil {
		return nil, nil
	}
	return load(ctx)
}

func loadSearchImages(ctx context.Context, workspaceID, datasetID string, hits []dataset.ImageHit) ([]*pb.ImageInput, error) {
	if len(hits) > attachments.MaxImages {
		return nil, errors.New("模型引用的图片检索结果超过图片数量限制，请调小 Top K")
	}
	images := make([]*pb.ImageInput, 0, len(hits))
	total := 0
	for i, hit := range hits {
		image, err := dataset.OpenSelectedImage(ctx, workspaceID, datasetID, hit)
		if err != nil {
			return nil, err
		}
		total += len(image.Data)
		if len(image.Data) > attachments.MaxBytes || total > attachments.MaxTotalBytes {
			return nil, attachments.ErrTooLarge
		}
		images = append(images, &pb.ImageInput{Data: image.Data, MimeType: image.MIMEType, Source: "turn", Ordinal: int32(i + 1)})
	}
	return images, nil
}
