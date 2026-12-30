package dataset

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/library/storage"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type DatasetImage = core_dataset.DatasetImage

type ImageContent struct {
	Data     []byte
	MIMEType string
	Name     string
}

type ImageHit struct {
	Image DatasetImage `json:"image"`
	Score float64      `json:"score"`
}

const (
	MaxImageBytes          = attachments.MaxBytes
	MaxImageSearchText     = 4096
	MaxImageSearchTopK     = 20
	imageSearchCandidates  = 100
	DefaultImageSearchTopK = 3

	ImageStatusPending  = "pending"
	ImageStatusIndexing = "indexing"
	ImageStatusReady    = "ready"
	ImageStatusFailed   = "failed"
	ImageStatusDisabled = "disabled"
)

var (
	ErrImageInvalid           = errors.New("请选择有效的静态 JPEG、PNG 或 WebP 图片，每张不超过 5 MiB 和 2000 万像素")
	ErrImageProfileChanged    = errors.New("图库绑定的模型配置已变更，请恢复原配置或创建新图库")
	ErrImageModelUnavailable  = errors.New("图库绑定的多模态向量模型暂不可用")
	ErrImageSearchUnavailable = errors.New("图片检索暂不可用")
	ErrImageRetryUnavailable  = errors.New("只能重试已启用且索引失败的图片")
)

func CreateImageDataset(ctx context.Context, workspaceID, userID, name, description, providerID, modelID string) (core_dataset.CoreDataset, error) {
	var ds core_dataset.CoreDataset
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if workspaceID == "" || userID == "" || name == "" || utf8.RuneCountInString(name) > 255 ||
		utf8.RuneCountInString(description) > 255 || providerID == "" || modelID == "" {
		return ds, exceptions.ErrInvalidArgument
	}
	profile, err := provider.ResolveImageEmbedding(ctx, workspaceID, providerID, modelID)
	if err != nil || profile == nil {
		return ds, ErrImageModelUnavailable
	}

	ds = core_dataset.CoreDataset{
		DatasetType: core_dataset.DatasetTypeImage,
		WorkspaceId: workspaceID, UserId: userID, Name: name, Description: description,
		Source: extractor.StorageUploadStorage, Provider: constant.DASHSCOPE, Model: &profile.Model,
		ImageProviderID: providerID, ImageModelID: modelID, ImageProfileFingerprint: imageProfileFingerprint(profile),
	}
	if err := database.DB.WithContext(ctx).Create(&ds).Error; err != nil {
		return core_dataset.CoreDataset{}, exceptions.ErrUnexcepted
	}
	return ds, nil
}

func imageProfileFingerprint(profile *datasetpb.ImageEmbeddingProfile) string {
	fields, _ := json.Marshal([]string{
		strings.TrimRight(strings.TrimSpace(profile.Host), "/"), profile.Model, strconv.Itoa(int(profile.Dimension)),
	})
	return imageDigest(fields)
}

func resolveImageProfile(ctx context.Context, ds core_dataset.CoreDataset) (*datasetpb.ImageEmbeddingProfile, error) {
	profile, err := provider.ResolveImageEmbedding(ctx, ds.WorkspaceId, ds.ImageProviderID, ds.ImageModelID)
	if err != nil || profile == nil {
		return nil, ErrImageModelUnavailable
	}
	if imageProfileFingerprint(profile) != ds.ImageProfileFingerprint {
		return nil, ErrImageProfileChanged
	}
	return profile, nil
}

func imageDatasetQuery(db *gorm.DB, workspaceID, datasetID string) *gorm.DB {
	return db.Where("id = ? AND workspace_id = ? AND dataset_type = ?", datasetID, workspaceID, core_dataset.DatasetTypeImage)
}

func imageRows(db *gorm.DB, workspaceID, datasetID string) *gorm.DB {
	return db.Model(&DatasetImage{}).Where("workspace_id = ? AND dataset_id = ? AND deleted_at IS NULL", workspaceID, datasetID)
}

func getImageDataset(db *gorm.DB, workspaceID, datasetID string, lock bool) (core_dataset.CoreDataset, error) {
	var ds core_dataset.CoreDataset
	if workspaceID == "" || datasetID == "" {
		return ds, exceptions.ErrInvalidArgument
	}
	if lock {
		db = db.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := imageDatasetQuery(db, workspaceID, datasetID).Take(&ds).Error
	return ds, imageDatabaseError(err)
}

func imageDatabaseError(err error) error {
	if err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return exceptions.ErrUnexcepted
}

func AddImage(ctx context.Context, workspaceID, userID, datasetID, uploadID string) (DatasetImage, error) {
	var row DatasetImage
	db := database.DB.WithContext(ctx)
	if _, err := getImageDataset(db, workspaceID, datasetID, false); err != nil {
		return row, err
	}
	original, err := readyUpload(ctx, workspaceID, userID, extractor.StorageUploadStorage, uploadID)
	if err != nil {
		return row, err
	}
	content, digest, err := readImageOriginal(ctx, original)
	if err != nil {
		return row, err
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		if _, err := getImageDataset(tx, workspaceID, datasetID, true); err != nil {
			return err
		}
		var current upload_storage.UploadStorage
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(
			"id = ? AND workspace_id = ? AND user_id = ? AND type = ? AND archived_at IS NULL",
			uploadID, workspaceID, userID, "datasets").Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !sameImageUpload(original, current) {
			return exceptions.ErrCoreUploadStorageNotReady
		}
		if err != nil {
			return exceptions.ErrUnexcepted
		}
		// Repeated requests for the same upload in one library return its existing row.
		err = imageRows(tx, workspaceID, datasetID).Where("upload_id = ?", uploadID).Take(&row).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return exceptions.ErrUnexcepted
		}
		row = DatasetImage{
			WorkspaceID: workspaceID, DatasetID: datasetID, UploadID: uploadID, Name: current.Name,
			MIMEType: content.MIMEType, SizeBytes: current.FileSize, Digest: digest,
			Enabled: true, Status: ImageStatusPending, Version: 1,
		}
		if err := tx.Create(&row).Error; err != nil {
			return exceptions.ErrUnexcepted
		}
		return imageDatabaseError(scheduleImageJob(tx, imageJobIndex, workspaceID, datasetID, row.ID, row.Version))
	})
	if err != nil {
		return DatasetImage{}, err
	}
	return row, nil
}

func sameImageUpload(before, after upload_storage.UploadStorage) bool {
	return after.Hash != nil && before.Hash != nil && *after.Hash == *before.Hash && *after.Hash != "" &&
		after.Path == before.Path && after.FileSize == before.FileSize && optionalString(after.ContentSHA256) == optionalString(before.ContentSHA256)
}

func optionalString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func readImageOriginal(ctx context.Context, upload upload_storage.UploadStorage) (ImageContent, string, error) {
	if upload.Path == "" || upload.Hash == nil || *upload.Hash == "" || upload.FileSize <= 0 {
		return ImageContent{}, "", exceptions.ErrCoreUploadStorageNotReady
	}
	declared := optionalString(upload.MimeType)
	if upload.FileSize > MaxImageBytes || (declared != "image/jpeg" && declared != "image/png" && declared != "image/webp") {
		return ImageContent{}, "", ErrImageInvalid
	}
	r, err := storage.Open(ctx, config.GetString("deepcore.disk_driver"), upload.Path)
	if err != nil {
		return ImageContent{}, "", exceptions.ErrCoreUploadStorageNotReady
	}
	defer r.Close()
	body, err := io.ReadAll(io.LimitReader(r, upload.FileSize+1))
	if err != nil || int64(len(body)) != upload.FileSize {
		return ImageContent{}, "", exceptions.ErrCoreUploadStorageNotReady
	}
	digest := imageDigest(body)
	if upload.ContentSHA256 != nil && *upload.ContentSHA256 != "" && *upload.ContentSHA256 != digest {
		return ImageContent{}, "", exceptions.ErrCoreUploadStorageNotReady
	}
	mimeType, err := validateDatasetImage(ctx, body, declared)
	if err != nil {
		return ImageContent{}, "", err
	}
	return ImageContent{Data: body, MIMEType: mimeType, Name: upload.Name}, digest, nil
}

func imageDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func validateDatasetImage(ctx context.Context, body []byte, declared string) (string, error) {
	mimeType, err := attachments.ValidateImage(ctx, body, declared)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", ErrImageInvalid
	}
	return mimeType, nil
}

func ListImages(ctx context.Context, workspaceID, datasetID string, limit, offset int) ([]DatasetImage, int64, error) {
	db := database.DB.WithContext(ctx)
	if _, err := getImageDataset(db, workspaceID, datasetID, false); err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 100 || offset < 0 {
		return nil, 0, exceptions.ErrInvalidArgument
	}
	var rows []DatasetImage
	var total int64
	if err := imageRows(db, workspaceID, datasetID).Count(&total).Error; err != nil {
		return nil, 0, exceptions.ErrUnexcepted
	}
	err := imageRows(db, workspaceID, datasetID).Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, total, imageDatabaseError(err)
}

func GetImageContent(ctx context.Context, workspaceID, datasetID, imageID string) (ImageContent, error) {
	return getImageContent(ctx, workspaceID, datasetID, imageID, nil)
}

func OpenSelectedImage(ctx context.Context, workspaceID, datasetID string, hit ImageHit) (ImageContent, error) {
	return getImageContent(ctx, workspaceID, datasetID, hit.Image.ID, &hit.Image.Version)
}

func getImageContent(ctx context.Context, workspaceID, datasetID, imageID string, version *int64) (ImageContent, error) {
	db := database.DB.WithContext(ctx)
	if _, err := getImageDataset(db, workspaceID, datasetID, false); err != nil {
		return ImageContent{}, err
	}
	var row DatasetImage
	query := imageRows(db, workspaceID, datasetID).Where("id = ?", imageID)
	if version != nil {
		query = query.Where("enabled = ? AND status = ? AND version = ?", true, ImageStatusReady, *version)
	}
	if err := query.Take(&row).Error; err != nil {
		return ImageContent{}, imageDatabaseError(err)
	}
	return readLinkedImage(ctx, row)
}

func readLinkedImage(ctx context.Context, row DatasetImage) (ImageContent, error) {
	var original upload_storage.UploadStorage
	err := database.DB.WithContext(ctx).Where("id = ? AND workspace_id = ? AND type = ?", row.UploadID, row.WorkspaceID, "datasets").Take(&original).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ImageContent{}, exceptions.ErrCoreUploadStorageNotReady
	}
	if err != nil {
		return ImageContent{}, exceptions.ErrUnexcepted
	}
	content, digest, err := readImageOriginal(ctx, original)
	if err != nil {
		return ImageContent{}, err
	}
	if digest != row.Digest || content.MIMEType != row.MIMEType || int64(len(content.Data)) != row.SizeBytes {
		return ImageContent{}, exceptions.ErrCoreUploadStorageNotReady
	}
	content.Name = row.Name
	return content, nil
}

func SearchImages(ctx context.Context, workspaceID, datasetID, text string, image *datasetpb.ImageBytes, topK int, threshold *float64) ([]ImageHit, error) {
	text = strings.TrimSpace(text)
	if (text == "") == (image == nil) || !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxImageSearchText ||
		topK < 0 || topK > MaxImageSearchTopK || threshold != nil && (math.IsNaN(*threshold) || *threshold < 0 || *threshold > 1) {
		return nil, exceptions.ErrInvalidArgument
	}
	db := database.DB.WithContext(ctx)
	ds, err := getImageDataset(db, workspaceID, datasetID, false)
	if err != nil {
		return nil, err
	}
	profile, err := resolveImageProfile(ctx, ds)
	if err != nil {
		return nil, err
	}
	if topK == 0 {
		topK = DefaultImageSearchTopK
	}
	req := &datasetpb.SearchImagesRequest{
		DatasetId: ds.ID, Profile: profile, TopK: imageSearchCandidates, ScoreThreshold: threshold,
	}
	if image == nil {
		req.Query = &datasetpb.SearchImagesRequest_Text{Text: text}
	} else {
		mimeType, err := validateDatasetImage(ctx, image.Data, image.MimeType)
		if err != nil {
			return nil, err
		}
		req.Query = &datasetpb.SearchImagesRequest_Image{Image: &datasetpb.ImageBytes{Data: image.Data, MimeType: mimeType}}
	}
	if grpc.Connection == nil {
		return nil, ErrImageSearchUnavailable
	}
	callCtx, cancel := context.WithTimeout(ctx, imageRPCTimeout)
	defer cancel()
	response, err := datasetpb.NewDatasetServiceClient(grpc.Connection).SearchImages(callCtx, req)
	if err != nil || response == nil {
		return nil, ErrImageSearchUnavailable
	}
	ranked := response.GetHits()
	result := make([]ImageHit, 0, topK)
	if len(ranked) == 0 {
		return result, nil
	}
	candidates := make([]string, 0, len(ranked))
	for _, hit := range ranked {
		if hit.GetImageId() != "" {
			candidates = append(candidates, hit.GetImageId())
		}
	}
	if len(candidates) == 0 {
		return result, nil
	}
	var rows []DatasetImage
	if err := imageRows(db, workspaceID, datasetID).
		Where("id IN ? AND enabled = ? AND status = ?", candidates, true, ImageStatusReady).Find(&rows).Error; err != nil {
		return nil, exceptions.ErrUnexcepted
	}
	byID := make(map[string]DatasetImage, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, hit := range ranked {
		row, ok := byID[hit.GetImageId()]
		if !ok || strconv.FormatInt(row.Version, 10) != hit.GetVersion() {
			continue
		}
		score := hit.GetScore()
		if math.IsNaN(score) || score < 0 || score > 1 || threshold != nil && score < *threshold {
			continue
		}
		result = append(result, ImageHit{Image: row, Score: score})
		delete(byID, row.ID)
		if len(result) == topK {
			break
		}
	}
	return result, nil
}

func SetImageEnabled(ctx context.Context, workspaceID, datasetID, imageID string, enabled bool) error {
	return editImage(ctx, workspaceID, datasetID, imageID, func(tx *gorm.DB, _ core_dataset.CoreDataset, row DatasetImage) error {
		if row.Enabled == enabled {
			return nil
		}
		if !enabled {
			if err := scheduleImageJob(tx, imageJobDelete, workspaceID, datasetID, row.ID, row.Version); err != nil {
				return exceptions.ErrUnexcepted
			}
			return imageDatabaseError(tx.Model(&row).Updates(map[string]any{
				"enabled": false, "status": ImageStatusDisabled, "error": "",
			}).Error)
		}
		return queueImageIndex(tx, row)
	})
}

func RetryImage(ctx context.Context, workspaceID, datasetID, imageID string) error {
	return editImage(ctx, workspaceID, datasetID, imageID, func(tx *gorm.DB, _ core_dataset.CoreDataset, row DatasetImage) error {
		if !row.Enabled || row.Status != ImageStatusFailed {
			return ErrImageRetryUnavailable
		}
		return queueImageIndex(tx, row)
	})
}

func DeleteImage(ctx context.Context, workspaceID, datasetID, imageID string) error {
	return editImage(ctx, workspaceID, datasetID, imageID, func(tx *gorm.DB, ds core_dataset.CoreDataset, row DatasetImage) error {
		if err := scheduleImageJob(tx, imageJobDelete, workspaceID, datasetID, row.ID, row.Version); err != nil {
			return exceptions.ErrUnexcepted
		}
		if err := tx.Model(&row).Updates(map[string]any{
			"enabled": false, "status": ImageStatusDisabled, "deleted_at": tx.NowFunc(),
		}).Error; err != nil {
			return exceptions.ErrUnexcepted
		}
		return imageDatabaseError(recordContentDeletion(tx, ds))
	})
}

func editImage(ctx context.Context, workspaceID, datasetID, imageID string, change func(*gorm.DB, core_dataset.CoreDataset, DatasetImage) error) error {
	return database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ds, err := getImageDataset(tx, workspaceID, datasetID, true)
		if err != nil {
			return err
		}
		var row DatasetImage
		err = imageRows(tx.Clauses(clause.Locking{Strength: "UPDATE"}), workspaceID, datasetID).Where("id = ?", imageID).Take(&row).Error
		if err != nil {
			return imageDatabaseError(err)
		}
		return change(tx, ds, row)
	})
}

func queueImageIndex(tx *gorm.DB, row DatasetImage) error {
	row.Version++
	err := tx.Model(&row).Updates(map[string]any{
		"enabled": true, "status": ImageStatusPending, "error": "", "version": row.Version,
	}).Error
	if err != nil {
		return exceptions.ErrUnexcepted
	}
	return imageDatabaseError(scheduleImageJob(tx, imageJobIndex, row.WorkspaceID, row.DatasetID, row.ID, row.Version))
}

func deleteImageDataset(ctx context.Context, ds core_dataset.CoreDataset) error {
	return imageDatabaseError(database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := getImageDataset(tx, ds.WorkspaceId, ds.ID, true); err != nil {
			return err
		}
		if err := tx.Delete(&ds).Error; err != nil {
			return err
		}
		if err := tx.Where("workspace_id = ? AND dataset_id = ?", ds.WorkspaceId, ds.ID).Delete(&DatasetImage{}).Error; err != nil {
			return err
		}
		return scheduleImageJob(tx, imageJobDeleteDataset, ds.WorkspaceId, ds.ID, "", 0)
	}))
}
