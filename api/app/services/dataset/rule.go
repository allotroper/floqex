package dataset

import (
	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset_process_rule"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
)

func GetDatasetProcessRule(dataset core_dataset.CoreDataset) (core_dataset_process_rule.CoreDatasetProcessRule, error) {
	if dataset.ID == "" {
		return core_dataset_process_rule.CoreDatasetProcessRule{}, exceptions.ErrCoreDatasetNotFound
	}

	return core_dataset_process_rule.GetBy("dataset_id", dataset.ID), nil
}

func UpdateDatasetProcessRule(dataset core_dataset.CoreDataset, processRule knowledge.ProcessRule) error {
	if dataset.ID == "" {
		return exceptions.ErrCoreDatasetNotFound
	}

	if processRule.Mode == "" {
		processRule.Mode = knowledge.ModeManual
	}

	if processRule.Mode == knowledge.ModeAutomatic {
		processRule.Rules = knowledge.AutomaticRules()
	} else if processRule.Mode != knowledge.ModeManual && processRule.Mode != knowledge.ModeHierarchical {
		return exceptions.ErrInvalidArgument
	}

	rule := core_dataset_process_rule.GetBy("dataset_id", dataset.ID)
	if rule.ID == "" {
		return exceptions.ErrCoreDatasetProcessRuleNotFound
	}

	rule.Mode = processRule.Mode
	rule.ProcessRule = processRule
	rule.Save()
	return nil
}
