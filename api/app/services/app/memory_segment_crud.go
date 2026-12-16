package app

import (
	"context"

	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	memsvc "github.com/allotroper/floqex/api/app/services/memory"
)

// CreateAppMemoryLibrarySegment 在应用记忆库下创建分段。
func CreateAppMemoryLibrarySegment(
	workspaceId, appId, libraryId, userId, segmentType, memoryType, content string,
	keywords []string,
) (*core_memory_segment.CoreMemorySegment, error) {
	if _, err := GetAppMemoryLibrary(workspaceId, appId, libraryId, userId); err != nil {
		return nil, err
	}
	return memsvc.CreateManualLibrarySegment(
		context.Background(),
		workspaceId, appId, libraryId,
		segmentType, memoryType, content,
		keywords,
	)
}

// UpdateAppMemoryLibrarySegment 更新分段内容或关键词。
func UpdateAppMemoryLibrarySegment(
	workspaceId, appId, libraryId, userId, segmentId string,
	content *string,
	keywords *[]string,
) error {
	if _, err := GetAppMemoryLibrary(workspaceId, appId, libraryId, userId); err != nil {
		return err
	}
	return memsvc.UpdateManualLibrarySegment(
		context.Background(),
		defaultMemorySegmentIndexer,
		workspaceId, appId, libraryId, segmentId,
		content, keywords,
	)
}

// DeleteAppMemoryLibrarySegment 删除分段。
func DeleteAppMemoryLibrarySegment(workspaceId, appId, libraryId, userId, segmentId string) error {
	if _, err := GetAppMemoryLibrary(workspaceId, appId, libraryId, userId); err != nil {
		return err
	}
	return memsvc.DeleteManualLibrarySegment(
		context.Background(),
		defaultMemorySegmentIndexer,
		workspaceId, appId, libraryId, segmentId,
	)
}
