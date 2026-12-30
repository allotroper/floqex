package dataset

import (
	"errors"
	"fmt"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset_process_rule"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
)

func GetDatasetProcessRule(dataset core_dataset.CoreDataset) (core_dataset_process_rule.CoreDatasetProcessRule, error) {
	if dataset.DatasetType == core_dataset.DatasetTypeImage {
		return core_dataset_process_rule.CoreDatasetProcessRule{}, exceptions.ErrInvalidArgument
	}
	if dataset.ID == "" {
		return core_dataset_process_rule.CoreDatasetProcessRule{}, exceptions.ErrCoreDatasetNotFound
	}

	return core_dataset_process_rule.GetBy("dataset_id", dataset.ID), nil
}

func normalizeProcessRule(rule *knowledge.ProcessRule) error {
	switch rule.Mode {
	case knowledge.ModeAutomatic:
		rule.Rules = knowledge.AutomaticRules()
	case knowledge.ModeManual, knowledge.ModeHierarchical:
		seg := rule.Rules.Segmentation
		maxTokens := min(config.GetInt("deepcore.indexing.max_segmentation_tokens_length", 4000), 4000)
		if seg.MaxTokens < 50 || seg.MaxTokens > maxTokens {
			return fmt.Errorf("分段最大长度应在 50 到 %d 个 Token 之间", maxTokens)
		}
		if seg.Separator == "" || seg.ChunkOverlap < 0 || seg.ChunkOverlap >= seg.MaxTokens {
			return errors.New("请填写分段标识符，并将重叠长度设为 0 到分段最大长度之间（不含上限）")
		}
	default:
		return exceptions.ErrInvalidArgument
	}
	return nil
}

func UpdateDatasetProcessRule(dataset core_dataset.CoreDataset, processRule knowledge.ProcessRule) error {
	if dataset.DatasetType == core_dataset.DatasetTypeImage {
		return exceptions.ErrInvalidArgument
	}
	if dataset.ID == "" {
		return exceptions.ErrCoreDatasetNotFound
	}

	if processRule.Mode == "" {
		processRule.Mode = knowledge.ModeManual
	}

	if err := normalizeProcessRule(&processRule); err != nil {
		return err
	}

	rule := core_dataset_process_rule.GetBy("dataset_id", dataset.ID)
	if rule.ID == "" {
		return exceptions.ErrCoreDatasetProcessRuleNotFound
	}

	rule.Mode = processRule.Mode
	rule.ProcessRule = processRule
	if rule.Save() != 1 {
		return exceptions.ErrUnexcepted
	}
	return nil
}
