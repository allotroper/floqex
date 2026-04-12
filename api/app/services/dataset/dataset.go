package dataset

import (
	"encoding/json"
	"errors"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/jobs/delete_dataset_index"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset_collection"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document_segment"
	"github.com/allotroper/floqex/api/app/models/core_dataset_process_rule"
	"github.com/allotroper/floqex/api/app/models/user"
	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/bus"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func CreateDataset(workspaceId string, userId string,
	name string, description string, provider string,
	source string, indexingMethod string, retrievalMethod string) core_dataset.CoreDataset {
	// TODO
	return core_dataset.CoreDataset{}
}

func InitDatasetWithDocument(
	workspaceId string, userId string,
	sourceType string, sourceId string,
	indexingMethod string,
	provider string, model string,
	processRule knowledge.ProcessRule,
	retrievalMethod knowledge.RetrievalMethod,
) (
	dataset core_dataset.CoreDataset,
	document core_dataset_document.CoreDatasetDocument,
	err error,
) {
	retrievalMethodJson, err := json.Marshal(retrievalMethod)
	if err != nil {
		return core_dataset.CoreDataset{}, core_dataset_document.CoreDatasetDocument{}, err
	}

	dataset = core_dataset.CoreDataset{
		BaseModel: models.BaseModel{
			ID: snowflake.GetStringID(),
		},
		WorkspaceId:     workspaceId,
		Name:            "",
		Description:     "导入您自己的文本数据实时写入数据以增强 LLM 的上下文。",
		UserId:          userId,
		Source:          sourceType,
		IndexingMethod:  indexingMethod,
		RetrievalMethod: (*json.RawMessage)(&retrievalMethodJson),
		Model:           &model,
		Provider:        provider,
	}

	document, err = CreateDocument(
		workspaceId, userId,
		dataset, sourceType, sourceId,
		indexingMethod, model,
		store.ProcessRule{Rule: processRule}, retrievalMethod,
	)

	if err != nil {
		return core_dataset.CoreDataset{}, core_dataset_document.CoreDatasetDocument{}, err
	}

	dataset.Name = document.Name

	dataset.Create()

	return dataset, document, nil
}

func GetDataset(id string) (core_dataset.CoreDataset, error) {
	if id == "" {
		return core_dataset.CoreDataset{}, exceptions.ErrInvalidArgument
	}

	return core_dataset.Get(id), nil
}

func SimplePageDataset(c *gin.Context, workspaceId string, data map[string]interface{}) (datasets []core_dataset.CoreDataset, pager paginator.Paging, err error) {
	if workspaceId == "" {
		return []core_dataset.CoreDataset{}, paginator.Paging{}, exceptions.ErrInvalidArgument
	}

	data["workspace_id"] = workspaceId
	datasets, pager = core_dataset.Paginate(c, 10, data)
	if len(datasets) == 0 {
		return
	}
	ids := make([]string, 0, len(datasets))
	userIDs := make([]string, 0, len(datasets))
	for i := range datasets {
		ids = append(ids, datasets[i].ID)
		if datasets[i].UserId != "" {
			userIDs = append(userIDs, datasets[i].UserId)
		}
	}
	counts := core_dataset_document.CountByDatasetIDs(ids)
	nameMap := user.MapNamesByIDs(userIDs)
	for i := range datasets {
		datasets[i].DocumentCount = counts[datasets[i].ID]
		datasets[i].CreatorName = nameMap[datasets[i].UserId]
	}
	return
}

func ValidateDatasetSetting(dataset core_dataset.CoreDataset) error {
	if dataset.IndexingMethod != store.IndexingMethodExpensive {
		return nil
	}

	var providerName, modelName, modelType string

	if dataset.RetrievalMethodStruct != nil &&
		dataset.RetrievalMethodStruct.Weights != nil &&
		dataset.RetrievalMethodStruct.Weights.Vector != nil {
		v := dataset.RetrievalMethodStruct.Weights.Vector
		if v.EmbeddingProviderId != "" && v.EmbeddingModelId != "" {
			var err error
			providerName, modelName, err = providerSvc.ResolveWorkspaceProviderModel(
				dataset.WorkspaceId,
				v.EmbeddingProviderId,
				v.EmbeddingModelId,
				constant.TextEmbedding,
			)
			if err != nil {
				return err
			}
			modelType = constant.TextEmbedding
		}
	}

	if providerName == "" {
		if dataset.Model == nil || *dataset.Model == "" {
			return errors.New("model is empty")
		}
		if dataset.Provider == "" {
			return errors.New("provider is empty")
		}
		modelType = model.BelongToType(*dataset.Model)
		providerName = dataset.Provider
		modelName = *dataset.Model
	}

	_, err := model.NewEntity(providerName, modelName, modelType)
	return err
}

func DeleteDataset(dataset core_dataset.CoreDataset) error {
	if dataset.ID == "" {
		return exceptions.ErrCoreDatasetNotFound
	}

	var collectionName string
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&dataset).Error; err != nil {
			return err
		}

		document := core_dataset_document.IsExist("dataset_id", dataset.ID)
		if document {
			if err := tx.Where("dataset_id = ?", dataset.ID).
				Delete(&core_dataset_document.CoreDatasetDocument{}).Error; err != nil {
				return err
			}
		}

		segment := core_dataset_document_segment.IsExist("dataset_id", dataset.ID)
		if segment {
			if err := tx.Where("dataset_id = ?", dataset.ID).
				Delete(&core_dataset_document_segment.CoreDatasetDocumentSegment{}).Error; err != nil {
				return err
			}
		}

		collection := core_dataset_collection.GetMulti(map[string]interface{}{"id": dataset.CollectionId})
		if collection.ID != "" {
			collectionName = collection.Name
			if err := tx.Delete(&collection).Error; err != nil {
				return err
			}
		}

		processRule := core_dataset_process_rule.GetMulti(map[string]interface{}{"dataset_id": dataset.ID})
		if processRule.ID != "" {
			if err := tx.Delete(&processRule).Error; err != nil {
				return err
			}
		}
		return nil
	})

	if err != nil {
		logger.ErrorString("Dataset", "Delete", err.Error())
		return exceptions.ErrUnexcepted
	}

	if collectionName != "" {
		dispatcher := bus.Dispatcher{}
		dsPayload := store.Dataset{
			ID:              dataset.ID,
			IndexingMethod:  dataset.IndexingMethod,
			Model:           *dataset.Model,
			Provider:        dataset.Provider,
			RetrievalMethod: *dataset.RetrievalMethodStruct,
			Collection: store.Collection{
				Name: collectionName,
			},
		}
		attachEmbeddingProviderRuntime(dataset.WorkspaceId, &dsPayload, dsPayload.RetrievalMethod)
		dispatcher.Dispatch(bus.NewJob(delete_dataset_index.DeleteDatasetIndicesJob{
			Dataset: dsPayload,
		}, true).OnQueue(delete_dataset_index.DeleteDatasetIndicesQueue))
	}

	return nil
}

func UpdateInformation(dataset core_dataset.CoreDataset, name string, description string) error {
	if dataset.ID == "" {
		return exceptions.ErrInvalidArgument
	}

	if err := database.DB.Model(&dataset).
		Updates(map[string]any{
			"name":        name,
			"description": description,
		}).Error; err != nil {
		logger.ErrorString("Dataset", "UpdateInformation", err.Error())
		return exceptions.ErrUnexcepted
	}

	return nil
}

func UpdateRetrievalMethod(
	dataset core_dataset.CoreDataset,
	retrievalMethod knowledge.RetrievalMethod,
	indexingMethod string, provider string, embeddingModel string) error {
	if dataset.ID == "" {
		return exceptions.ErrInvalidArgument
	}

	if indexingMethod == "" {
		indexingMethod = store.IndexingMethodExpensive
	}
	if indexingMethod != store.IndexingMethodExpensive {
		return exceptions.ErrInvalidArgument
	}

	rm, _ := json.Marshal(retrievalMethod)
	if err := database.DB.Model(&dataset).
		Updates(map[string]any{
			"retrieval_method": rm,
			"indexing_method":  indexingMethod,
			"model":            embeddingModel,
			"provider":         provider,
		}).Error; err != nil {
		logger.ErrorString("Dataset", "UpdateRetrievalMethod", err.Error())
		return exceptions.ErrUnexcepted
	}

	return nil
}
