package memory

import (
	"context"

	"github.com/allotroper/floqex/api/app/models/core_memory_library"
)

// MemorySegmentIndexer 记忆分段向量索引的端口，由 app 等上层注入具体实现（通常对接 dataset 服务），
// 避免 memory 包直接依赖 dataset，从而与 HTTP controller / 应用编排层解耦。
type MemorySegmentIndexer interface {
	DeleteSegmentNodes(ctx context.Context, workspaceID, appID string, lib core_memory_library.CoreMemoryLibrary, nodeIDs []string) error
	WriteSegmentContent(ctx context.Context, workspaceID, appID string, lib core_memory_library.CoreMemoryLibrary, content string, opt MemorySegmentWriteIndexOption) (MemorySegmentWriteIndexResult, error)
}

// MemorySegmentWriteIndexOption 写回向量索引时的选项（语义对齐 dataset.WriteSegmentOption，但不暴露 dataset 类型）。
type MemorySegmentWriteIndexOption struct {
	IndexNodeID   string
	IndexNodeHash string
	Source        string
	StartIndex    int
	SegmentType   string
	Keywords      []string
	IsAutoKeyword bool
}

// MemorySegmentWriteIndexResult 向量写入结果。
type MemorySegmentWriteIndexResult struct {
	IndexNodeID   string
	IndexNodeHash string
	Keywords      []string
}
