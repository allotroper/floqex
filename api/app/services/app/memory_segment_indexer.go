package app

import (
	"context"

	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	datasetSvc "github.com/allotroper/floqex/api/app/services/dataset"
	memsvc "github.com/allotroper/floqex/api/app/services/memory"
)

// datasetMemorySegmentIndexer 将 MemorySegmentIndexer 桥接到 dataset 服务（由 app 层编排，HTTP controller 不直接使用）。
type datasetMemorySegmentIndexer struct{}

func (datasetMemorySegmentIndexer) DeleteSegmentNodes(
	ctx context.Context,
	workspaceID, appID string,
	lib core_memory_library.CoreMemoryLibrary,
	nodeIDs []string,
) error {
	_ = workspaceID
	_ = appID
	ds := memsvc.LibraryDatasetDescriptor(lib)
	return datasetSvc.DeleteSegmentNodes(ctx, ds, nodeIDs)
}

func (datasetMemorySegmentIndexer) WriteSegmentContent(
	ctx context.Context,
	workspaceID, appID string,
	lib core_memory_library.CoreMemoryLibrary,
	content string,
	opt memsvc.MemorySegmentWriteIndexOption,
) (memsvc.MemorySegmentWriteIndexResult, error) {
	ds := memsvc.LibraryDatasetDescriptor(lib)
	payload, err := datasetSvc.WriteSegment(ctx, workspaceID, appID, ds, content, datasetSvc.WriteSegmentOption{
		IndexNodeID:   opt.IndexNodeID,
		IndexNodeHash: opt.IndexNodeHash,
		Source:        opt.Source,
		StartIndex:    opt.StartIndex,
		SegmentType:   opt.SegmentType,
		Keywords:      opt.Keywords,
		IsAutoKeyword: opt.IsAutoKeyword,
	})
	if err != nil {
		return memsvc.MemorySegmentWriteIndexResult{}, err
	}
	return memsvc.MemorySegmentWriteIndexResult{
		IndexNodeID:   payload.IndexNodeID,
		IndexNodeHash: payload.IndexNodeHash,
		Keywords:      payload.Keywords,
	}, nil
}

// defaultMemorySegmentIndexer 供应用 HTTP 等入口使用的默认向量同步实现（对接 dataset）。
var defaultMemorySegmentIndexer memsvc.MemorySegmentIndexer = datasetMemorySegmentIndexer{}
