package knowledge_base

import (
	"context"
	"strings"
	"sync"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"

	"github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

type Node struct {
	base.Node

	DatasetType      string                                          `json:"dataset_type,omitempty"`
	ImageQueryMode   string                                          `json:"image_query_mode,omitempty"`
	ImageQuerySource *base.AttachmentSource                          `json:"image_query_source,omitempty"`
	ImageAccess      *attachments.ImageAccess                        `json:"-"`
	LoadQueryImages  func(context.Context) ([]*pb.ImageInput, error) `json:"-"`
	selectionMu      sync.RWMutex
	selectedImages   func(context.Context) ([]*pb.ImageInput, error)

	DatabaseID      string                     `json:"database_id"`
	RetrievalMethod *knowledge.RetrievalMethod `json:"retrieval_method,omitempty"`
}

func Create() (node *Node) {
	node = new(Node)
	node.ID = "knowledge_base"
	node.Name = "知识库"
	node.Description = "从知识库检索分段"
	node.IconSvg = icons.KnowledgeBase
	node.Slug = constant.NodeObjectSlugKnowledgeBase
	node.Inputs = &base.Inputs{Data: []base.Input{
		{Name: "query", Type: constant.ParameterTypeString},
	}}
	node.Outputs = &base.Outputs{Data: []base.Output{
		{Name: "segment_results", Type: constant.ParameterTypeArray},
		{Name: "segment_text", Type: constant.ParameterTypeString},
	}}
	return
}

func (node *Node) Convert() base.WorkflowNode {
	node.Node.Convert()
	return node
}

func cloneRetrievalMethod(src *knowledge.RetrievalMethod) knowledge.RetrievalMethod {
	if src == nil {
		return knowledge.RetrievalMethod{}
	}
	rm := *src
	if src.ScoreThreshold != nil {
		v := *src.ScoreThreshold
		rm.ScoreThreshold = &v
	}
	if src.Weights != nil {
		w := *src.Weights
		if src.Weights.Vector != nil {
			vv := *src.Weights.Vector
			w.Vector = &vv
		}
		if src.Weights.Keyword != nil {
			kw := *src.Weights.Keyword
			w.Keyword = &kw
		}
		rm.Weights = &w
	}
	return rm
}

// mergeDatasetEmbeddingIntoWorkflowVector 仅用知识库侧索引对应的向量模型字段覆盖工作流权重中的 vector（线性权重等仍保留工作流配置）。
func mergeDatasetEmbeddingIntoWorkflowVector(rm *knowledge.RetrievalMethod, dsRetrieval *knowledge.RetrievalMethod) {
	if rm == nil || dsRetrieval == nil || dsRetrieval.Weights == nil || dsRetrieval.Weights.Vector == nil {
		return
	}
	src := dsRetrieval.Weights.Vector
	if rm.Weights == nil {
		rm.Weights = &knowledge.Weights{}
	}
	if rm.Weights.Vector == nil {
		rm.Weights.Vector = &knowledge.WeightVector{}
	}
	v := rm.Weights.Vector
	wfWeight := v.Weight
	v.EmbeddingModel = src.EmbeddingModel
	v.EmbeddingModelId = src.EmbeddingModelId
	v.EmbeddingModelOverride = src.EmbeddingModelOverride
	v.EmbeddingProviderId = src.EmbeddingProviderId
	if wfWeight != 0 {
		v.Weight = wfWeight
	} else if src.Weight > 0 {
		v.Weight = src.Weight
	}
}

func (node *Node) buildRetrievalMethod(dsRetrieval *knowledge.RetrievalMethod) knowledge.RetrievalMethod {
	var rm knowledge.RetrievalMethod
	if node.RetrievalMethod != nil {
		rm = cloneRetrievalMethod(node.RetrievalMethod)
	}
	if rm.TopK <= 0 {
		rm.TopK = 5
	}
	mergeDatasetEmbeddingIntoWorkflowVector(&rm, dsRetrieval)
	return rm
}

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	events := make(chan base.Event)
	finalCh := make(chan base.FinalResult, 1)
	close(events)

	node.selectionMu.Lock()
	node.selectedImages = nil
	node.selectionMu.Unlock()

	go func() {
		out := node.Outputs
		if out == nil {
			out = &base.Outputs{Data: []base.Output{}}
		}

		databaseID := node.DatabaseID
		if databaseID == "" {
			databaseID = nodeutils.GetInputString(node.Inputs, "database_id")
		}
		if databaseID == "" {
			finalCh <- nodeutils.FailField(node.Inputs, out, "database_id", "请在知识库节点选择知识库")
			return
		}

		ds, err := dataset.GetDataset(databaseID)
		if err != nil {
			finalCh <- nodeutils.FailFromError(node.Inputs, out, err)
			return
		}
		if ds.ID == "" || node.WorkspaceID == "" || ds.WorkspaceId != node.WorkspaceID {
			finalCh <- nodeutils.FailField(node.Inputs, out, "database_id", "知识库不存在")
			return
		}

		if node.SearchesImages() != (ds.DatasetType == "image") {
			finalCh <- nodeutils.FailField(node.Inputs, out, "database_id", "知识库类型与节点配置不一致，请重新选择知识库")
			return
		}
		if node.SearchesImages() {
			finalCh <- node.runImageSearch(ctx, out)
			return
		}

		query := nodeutils.GetInputString(node.Inputs, "query")
		if query == "" {
			finalCh <- nodeutils.FailField(node.Inputs, out, "inputs.query", "知识库节点缺少 query 输入")
			return
		}

		if ds.RetrievalMethodStruct == nil {
			finalCh <- nodeutils.FailField(node.Inputs, out, "database_id", "知识库未配置检索/索引信息")
			return
		}

		retrievalMethod := node.buildRetrievalMethod(ds.RetrievalMethodStruct)
		if strings.TrimSpace(retrievalMethod.SearchMethod) == "" {
			finalCh <- nodeutils.FailField(node.Inputs, out, "retrieval_method", "知识库节点未在工作流中配置检索方式（retrieval_method）")
			return
		}

		docs, err := dataset.SearchSegments(ctx, ds, query, retrievalMethod)
		if err != nil {
			finalCh <- nodeutils.FailFromError(node.Inputs, out, err)
			return
		}

		texts := make([]string, 0, len(docs))
		for _, doc := range docs {
			if doc.PageContent != "" {
				texts = append(texts, doc.PageContent)
			}
		}
		var outVal interface{} = texts
		if o := nodeutils.FindOutput(out, "segment_results"); o != nil {
			nodeutils.SetOutputValue(o, outVal)
		} else {
			out.Data = append(out.Data, base.Output{
				Name:  "segment_results",
				Type:  constant.ParameterTypeArray,
				Value: &outVal,
			})
		}
		// 保留旧图的数组输出，仅为声明了文本输出的节点拼接可直接展示的片段。
		if o := nodeutils.FindOutput(out, "segment_text"); o != nil {
			text := strings.Join(texts, "\n\n---\n\n")
			if len(texts) == 0 {
				text = "未检索到相关内容，请尝试更换关键词。"
			}
			nodeutils.SetOutputValue(o, text)
		}

		finalCh <- base.FinalResult{
			Status:  base.RunStatusSuccess,
			Inputs:  node.Inputs,
			Outputs: out,
		}
	}()

	return base.NodeRunResult{
		Events: events,
		Final:  func() base.FinalResult { return <-finalCh },
		Cancel: func() {},
	}
}
