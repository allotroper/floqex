package dataset

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	imageJobIndex         = "index"
	imageJobDelete        = "delete"
	imageJobDeleteDataset = "delete_dataset"

	imageIndexPollInterval = time.Second
	imageRPCTimeout        = 45 * time.Second
	imageJobTimeout        = time.Minute
	imageJobLease          = 2 * time.Minute
)

func scheduleImageJob(tx *gorm.DB, kind, workspaceID, datasetID, imageID string, version int64) error {
	job := core_dataset.ImageIndexJob{
		Kind: kind, WorkspaceID: workspaceID, DatasetID: datasetID, ImageID: imageID,
		Version: version, AvailableAt: time.Now().UTC(),
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "dataset_id"}, {Name: "image_id"}, {Name: "version"}, {Name: "kind"}},
		DoNothing: true,
	}).Create(&job).Error
}

// RunImageIndexWorker consumes committed image jobs until the caller cancels ctx.
// Each claim is leased so a new worker can recover after a stopped process.
func RunImageIndexWorker(ctx context.Context) {
	if database.DB == nil || !database.DB.WithContext(ctx).Migrator().HasTable(&core_dataset.ImageIndexJob{}) {
		return
	}
	ticker := time.NewTicker(imageIndexPollInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		found, err := runImageJob(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.ErrorString("ImageIndexWorker", "Run", "无法处理图库索引任务")
		}
		if found && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runImageJob(ctx context.Context) (bool, error) {
	job, err := claimImageJob(ctx)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	workCtx, cancel := context.WithTimeout(ctx, imageJobTimeout)
	defer cancel()
	err = executeImageJob(workCtx, job)
	if ctx.Err() != nil {
		// On shutdown leave the claim recoverable. Remote writes use a stable
		// image version, so the next worker can safely run the same job.
		return true, ctx.Err()
	}
	return true, finishImageJob(ctx, job, err)
}

func claimImageJob(ctx context.Context) (core_dataset.ImageIndexJob, error) {
	var job core_dataset.ImageIndexJob
	now := time.Now().UTC()
	db := database.DB.WithContext(ctx)
	err := db.Transaction(func(tx *gorm.DB) error {
		// A scoped delete must wait for its same-version index. Whole-library
		// deletion waits for remaining index jobs to stop before deleting the
		// collection. Scoped deletes are independently idempotent and cannot
		// recreate a deleted collection.
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("available_at <= ? AND (lease_until IS NULL OR lease_until <= ?)", now, now).
			Where(`(kind <> ? OR NOT EXISTS (
				SELECT 1 FROM core_dataset_image_index_jobs AS prior
				WHERE prior.dataset_id = core_dataset_image_index_jobs.dataset_id
					AND prior.image_id = core_dataset_image_index_jobs.image_id
					AND prior.version = core_dataset_image_index_jobs.version AND prior.kind = ?
			))`, imageJobDelete, imageJobIndex).
			Where(`(kind <> ? OR NOT EXISTS (
				SELECT 1 FROM core_dataset_image_index_jobs AS prior
				WHERE prior.dataset_id = core_dataset_image_index_jobs.dataset_id AND prior.kind = ?
			))`, imageJobDeleteDataset, imageJobIndex).
			Order("available_at, id").Take(&job).Error
		if err != nil {
			return err
		}

		job.Attempts++
		job.LeaseToken = uuid.NewString()
		until := now.Add(imageJobLease)
		job.LeaseUntil = &until
		result := tx.Model(&core_dataset.ImageIndexJob{}).
			Where("id = ? AND (lease_until IS NULL OR lease_until <= ?)", job.ID, now).
			UpdateColumns(map[string]any{"lease_until": until, "lease_token": job.LeaseToken, "attempts": job.Attempts})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	return job, err
}

func executeImageJob(ctx context.Context, job core_dataset.ImageIndexJob) error {
	if job.Kind == imageJobIndex {
		return executeImageIndex(ctx, job)
	}
	if grpc.Connection == nil {
		return ErrImageSearchUnavailable
	}
	req := &datasetpb.DeleteImagesRequest{DatasetId: job.DatasetID}
	if job.Kind == imageJobDelete {
		req.ImageId = job.ImageID
		req.Version = strconv.FormatInt(job.Version, 10)
	}
	callCtx, cancel := context.WithTimeout(ctx, imageRPCTimeout)
	defer cancel()
	resp, err := datasetpb.NewDatasetServiceClient(grpc.Connection).DeleteImages(callCtx, req)
	if err != nil || resp == nil || !resp.GetDeleted() {
		return ErrImageSearchUnavailable
	}
	return nil
}

func executeImageIndex(ctx context.Context, job core_dataset.ImageIndexJob) error {
	db := database.DB.WithContext(ctx)
	ds, err := getImageDataset(db, job.WorkspaceID, job.DatasetID, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var row DatasetImage
	if err := currentIndexImage(db, job).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	// This condition prevents a delayed claim from starting a disabled or
	// superseded image. The finish transaction uses the same version fence.
	started := currentIndexImage(db, job).UpdateColumns(map[string]any{
		"status": ImageStatusIndexing, "updated_at": db.NowFunc(),
	})
	if started.Error != nil || started.RowsAffected != 1 {
		return started.Error
	}
	profile, err := resolveImageProfile(ctx, ds)
	if err != nil {
		return err
	}
	content, err := readLinkedImage(ctx, row)
	if err != nil {
		return err
	}
	if grpc.Connection == nil {
		return ErrImageSearchUnavailable
	}
	callCtx, cancel := context.WithTimeout(ctx, imageRPCTimeout)
	defer cancel()
	resp, err := datasetpb.NewDatasetServiceClient(grpc.Connection).IndexImage(callCtx, &datasetpb.IndexImageRequest{
		DatasetId: job.DatasetID, ImageId: job.ImageID, Version: strconv.FormatInt(job.Version, 10),
		Profile: profile, Image: &datasetpb.ImageBytes{MimeType: content.MIMEType, Data: content.Data},
	})
	if err != nil || resp == nil || !resp.GetIndexed() {
		return ErrImageSearchUnavailable
	}
	return nil
}

func finishImageJob(ctx context.Context, job core_dataset.ImageIndexJob, workErr error) error {
	return database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var claimed core_dataset.ImageIndexJob
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND lease_token = ?", job.ID, job.LeaseToken).Take(&claimed).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}

		if job.Kind == imageJobIndex {
			if err := finishImageIndex(tx, job, workErr); err != nil {
				return err
			}
		} else if workErr != nil {
			wait := time.Second * (1 << min(job.Attempts, 8))
			return tx.Model(&claimed).Updates(map[string]any{
				"available_at": time.Now().UTC().Add(wait), "lease_until": nil, "lease_token": "",
			}).Error
		} else if job.Kind == imageJobDelete {
			if err := tx.Where("id = ? AND workspace_id = ? AND dataset_id = ? AND version = ? AND deleted_at IS NOT NULL",
				job.ImageID, job.WorkspaceID, job.DatasetID, job.Version).Delete(&DatasetImage{}).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&claimed).Error
	})
}

func currentIndexImage(db *gorm.DB, job core_dataset.ImageIndexJob) *gorm.DB {
	return imageRows(db, job.WorkspaceID, job.DatasetID).
		Where("id = ? AND version = ? AND enabled = ? AND status IN ?", job.ImageID, job.Version, true,
			[]string{ImageStatusPending, ImageStatusIndexing})
}

func finishImageIndex(tx *gorm.DB, job core_dataset.ImageIndexJob, workErr error) error {
	status, message := ImageStatusReady, ""
	if workErr != nil {
		status, message = ImageStatusFailed, imageIndexErrorMessage(workErr)
	}
	result := currentIndexImage(tx, job).
		UpdateColumns(map[string]any{"status": status, "error": message, "updated_at": tx.NowFunc()})
	if result.Error != nil {
		return result.Error
	}
	if workErr != nil || result.RowsAffected != 1 {
		// A timed-out RPC may have written its vector. Keep its cleanup durable,
		// including when the operation was superseded by disable or deletion.
		return scheduleImageJob(tx, imageJobDelete, job.WorkspaceID, job.DatasetID, job.ImageID, job.Version)
	}
	return nil
}

func imageIndexErrorMessage(err error) string {
	switch {
	case errors.Is(err, ErrImageProfileChanged):
		return ErrImageProfileChanged.Error()
	case errors.Is(err, ErrImageModelUnavailable):
		return ErrImageModelUnavailable.Error()
	case errors.Is(err, ErrImageInvalid):
		return ErrImageInvalid.Error()
	case errors.Is(err, exceptions.ErrCoreUploadStorageNotReady):
		return exceptions.ErrCoreUploadStorageNotReady.Error()
	default:
		return "图片索引失败，请重试"
	}
}
