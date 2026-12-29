package provider

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

var (
	ErrVisionRPC      = errors.New("当前推理服务不支持图片输入，请升级推理服务")
	ErrVisionDisabled = errors.New("当前模型未开启图片输入")
	ErrVisionLimit    = errors.New("图片或请求总量超限，请减少图片数量、尺寸或上下文长度")
	ErrVisionInput    = errors.New("图片输入无效，请检查图片格式和内容")
	ErrVisionFailed   = errors.New("图片推理失败，请检查模型是否支持图片输入")
)

func chatModelQuery(db *gorm.DB, workspaceID, providerID, modelID string) *gorm.DB {
	return db.Table("core_providers AS p").
		Joins("JOIN core_provider_models AS m ON m.provider_id = p.id").
		Where("p.workspace_id = ? AND p.id = ? AND p.is_available = ?", workspaceID, providerID, true).
		Where("m.id = ? AND m.model_type = ? AND m.is_available = ?", modelID, constant.LLM, true)
}

func visionEnabled(configs []byte) bool {
	var opts map[string]json.RawMessage
	return json.Unmarshal(configs, &opts) == nil && string(opts["supports_vision"]) == "true"
}

// SupportsVision reads the current model capability without loading credentials.
// Saved node names or client-supplied flags cannot grant the capability.
func SupportsVision(db *gorm.DB, workspaceID, providerID, modelID string) (bool, error) {
	workspaceID, providerID, modelID = strings.TrimSpace(workspaceID), strings.TrimSpace(providerID), strings.TrimSpace(modelID)
	if db == nil || workspaceID == "" || providerID == "" || modelID == "" {
		return false, ErrVisionDisabled
	}
	var row struct {
		ProviderName string
		Configs      json.RawMessage
	}
	err := chatModelQuery(db, workspaceID, providerID, modelID).
		Select("p.provider_name, m.configs").Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, ErrVisionDisabled
		}
		return false, ErrStorage
	}
	return model_provider.SupportsModelType(row.ProviderName, constant.LLM) && visionEnabled(row.Configs), nil
}

// CheckVisionRequest uses the settings resolved with the live credentials.
// Include the entire request, especially tool schemas and history, in the
// server's 20 MiB receive budget. A partial image set is never dispatched.
func CheckVisionRequest(model *pb.ChatGenerateWorkerRequest, request proto.Message) error {
	images := model.GetImages()
	if len(images) == 0 {
		return nil
	}
	if !visionEnabled([]byte(model.GetModelConfigs())) {
		return ErrVisionDisabled
	}
	if len(images) > 4 || proto.Size(request) > 20<<20 {
		return ErrVisionLimit
	}
	total := 0
	for _, image := range images {
		n := len(image.GetData())
		total += n
		if n > 5<<20 || total > 12<<20 {
			return ErrVisionLimit
		}
		if n == 0 || image.GetMimeType() != "image/png" && image.GetMimeType() != "image/jpeg" && image.GetMimeType() != "image/webp" {
			return ErrVisionInput
		}
	}
	return nil
}

// VisionRPCError hides upstream messages, including request echoes. In
// particular an old server must never make us silently retry without images.
func VisionRPCError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if IsModelOutputLimit(err) {
		return err
	}
	switch status.Code(err) {
	case codes.Unimplemented:
		return ErrVisionRPC
	case codes.FailedPrecondition:
		return ErrVisionDisabled
	case codes.ResourceExhausted:
		return ErrVisionLimit
	default:
		return ErrVisionFailed
	}
}
