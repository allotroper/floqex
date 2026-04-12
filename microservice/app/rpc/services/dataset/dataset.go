package dataset

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	svc "github.com/allotroper/floqex/microservice/app/service/dataset"
	"github.com/allotroper/floqex/microservice/library/deepcore/cleaner"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/deepcore/vector"
	"github.com/allotroper/floqex/microservice/library/hash"
	jiebautil "github.com/allotroper/floqex/microservice/library/jieba"
	"github.com/google/uuid"
	"github.com/yanyiwu/gojieba"
)

type Service struct {
	dataset.UnimplementedDatasetServiceServer
}

var _ dataset.DatasetServiceServer = (*Service)(nil)

func (p *Service) HitTesting(ctx context.Context, req *dataset.HitTestingRequest) (resp *dataset.HitTestingResponse, err error) {
	resp = &dataset.HitTestingResponse{}

	var retrievalModel knowledge.RetrievalMethod
	_ = json.Unmarshal([]byte(req.RetrievalMethod), &retrievalModel)

	var ds store.Dataset
	_ = json.Unmarshal([]byte(req.Dataset), &ds)

	docs, err := svc.SearchSegments(ds, req.Query, retrievalModel, "")

	if err != nil {
		return resp, err
	}

	results, _ := json.Marshal(docs)

	resp.Results = string(results)

	return resp, err
}

func (p *Service) SearchSegments(ctx context.Context, req *dataset.SearchSegmentsRequest) (resp *dataset.SearchSegmentsResponse, err error) {
	resp = &dataset.SearchSegmentsResponse{}

	var retrievalModel knowledge.RetrievalMethod
	_ = json.Unmarshal([]byte(req.RetrievalMethod), &retrievalModel)

	var ds store.Dataset
	_ = json.Unmarshal([]byte(req.Dataset), &ds)

	docs, err := svc.SearchSegments(ds, req.Query, retrievalModel, strings.TrimSpace(req.SegmentType))
	if err != nil {
		return resp, err
	}

	results, _ := json.Marshal(docs)
	resp.Results = string(results)
	return resp, err
}

func (p *Service) WriteSegment(ctx context.Context, req *dataset.WriteSegmentRequest) (resp *dataset.WriteSegmentResponse, err error) {
	resp = &dataset.WriteSegmentResponse{}

	var ds store.Dataset
	if err = json.Unmarshal([]byte(req.Dataset), &ds); err != nil {
		return resp, err
	}
	if ds.Collection.Name == "" {
		return resp, fmt.Errorf("dataset collection name is empty")
	}

	content := cleaner.RemoveLeadingSymbols(req.Content)
	if content == "" {
		return resp, fmt.Errorf("segment content is empty")
	}

	indexNodeID := req.IndexNodeId
	if indexNodeID == "" {
		indexNodeID = uuid.NewString()
	}
	indexNodeHash := req.IndexNodeHash
	if indexNodeHash == "" {
		indexNodeHash = hash.TextHash(content)
	}

	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "user-memory"
	}

	kwList := resolveSegmentKeywords(content, req.Keywords, req.IsAutoKeyword)
	doc := document.Document{
		PageContent: content,
		MetaData: document.MetaData{
			Source:       source,
			StartIndex:   int(req.StartIndex),
			SegmentType:  strings.TrimSpace(req.SegmentType),
			DocumentId:   indexNodeID,
			DocumentHash: indexNodeHash,
			Keywords:     segmentKeywordsMetaString(kwList),
		},
		Provider: &ds.Provider,
	}
	v := vector.New(ds, nil)
	if err = v.Create([]document.Document{doc}); err != nil {
		return resp, err
	}

	resp.IndexNodeId = indexNodeID
	resp.IndexNodeHash = indexNodeHash
	resp.Keywords = kwList
	return resp, nil
}

func (p *Service) DeleteSegmentNodes(ctx context.Context, req *dataset.DeleteSegmentNodesRequest) (resp *dataset.DeleteSegmentNodesResponse, err error) {
	resp = &dataset.DeleteSegmentNodesResponse{}

	var ds store.Dataset
	if err = json.Unmarshal([]byte(req.Dataset), &ds); err != nil {
		return resp, err
	}
	if ds.Collection.Name == "" {
		return resp, fmt.Errorf("dataset collection name is empty")
	}

	if len(req.NodeIds) == 0 {
		return resp, nil
	}

	v := vector.New(ds, nil)
	if err = v.DeleteNodeByIds(req.NodeIds); err != nil {
		return resp, err
	}
	resp.Deleted = true
	return resp, nil
}

func (p *Service) DeleteDatasetCollection(ctx context.Context, req *dataset.DeleteDatasetCollectionRequest) (resp *dataset.DeleteDatasetCollectionResponse, err error) {
	resp = &dataset.DeleteDatasetCollectionResponse{}

	var ds store.Dataset
	if err = json.Unmarshal([]byte(req.Dataset), &ds); err != nil {
		return resp, err
	}
	if strings.TrimSpace(ds.Collection.Name) == "" && strings.TrimSpace(ds.ID) == "" {
		return resp, fmt.Errorf("dataset collection name and id are empty")
	}

	v := vector.New(ds, nil)
	if err = v.Delete(); err != nil {
		// 幂等：向量库中已无该 class 时视为已删除
		if strings.Contains(err.Error(), "collection does not exist") {
			resp.Deleted = true
			return resp, nil
		}
		return resp, err
	}
	resp.Deleted = true
	return resp, nil
}

func segmentKeywordsMetaString(keywords []string) string {
	if len(keywords) == 0 {
		return ""
	}
	return strings.Join(keywords, "/")
}

func resolveSegmentKeywords(content string, keywords []string, isAutoKeyword bool) []string {
	if isAutoKeyword {
		return extractSegmentKeywords(content)
	}
	return normalizeSegmentKeywords(keywords)
}

func normalizeSegmentKeywords(keywords []string) []string {
	if len(keywords) == 0 {
		return []string{}
	}

	out := make([]string, 0, len(keywords))
	seen := make(map[string]struct{}, len(keywords))
	for _, keyword := range keywords {
		keyword = strings.TrimSpace(keyword)
		if keyword == "" {
			continue
		}
		if _, ok := seen[keyword]; ok {
			continue
		}
		seen[keyword] = struct{}{}
		out = append(out, keyword)
	}
	return out
}

// extractSegmentKeywords 与写入向量元数据的 Keywords 一致，同时通过 RPC 返回给 API 落库。
func extractSegmentKeywords(content string) []string {
	jb := gojieba.NewJieba()
	defer jb.Free()
	return jb.Extract(jiebautil.RemoveStrNoiseWords(content), 5)
}
