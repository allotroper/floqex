package dataset_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	appgrpc "github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/library/snowflake"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type imageRPCFixture struct {
	pb.UnimplementedDatasetServiceServer
	mu      sync.Mutex
	fail    bool
	indexed []string
	deleted []string
	hits    []*pb.ImageHit
	queries []string
}

func (f *imageRPCFixture) IndexImage(_ context.Context, req *pb.IndexImageRequest) (*pb.IndexImageResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.GetProfile().GetDimension() != 2560 || req.GetProfile().GetModel() != "qwen3-vl-embedding" ||
		req.GetProfile().GetSecretKey() != "test-key" || req.GetImage().GetMimeType() != "image/png" ||
		len(req.GetImage().GetData()) == 0 || req.GetDatasetId() == "" || req.GetImageId() == "" {
		return nil, status.Error(codes.InvalidArgument, "invalid indexing payload")
	}
	f.indexed = append(f.indexed, req.GetVersion())
	if f.fail {
		return nil, status.Error(codes.Unavailable, "fixture failure")
	}
	return &pb.IndexImageResponse{Indexed: true}, nil
}

func (f *imageRPCFixture) SearchImages(_ context.Context, req *pb.SearchImagesRequest) (*pb.SearchImagesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch op := req.Query.(type) {
	case *pb.SearchImagesRequest_Text:
		f.queries = append(f.queries, op.Text)
	case *pb.SearchImagesRequest_Image:
		f.queries = append(f.queries, op.Image.GetMimeType())
	}
	return &pb.SearchImagesResponse{Hits: append([]*pb.ImageHit(nil), f.hits...)}, nil
}

func (f *imageRPCFixture) DeleteImages(_ context.Context, req *pb.DeleteImagesRequest) (*pb.DeleteImagesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, req.GetImageId()+":"+req.GetVersion())
	return &pb.DeleteImagesResponse{Deleted: true}, nil
}

func TestImageDatasetLifecycle(t *testing.T) {
	t.Setenv("APPENV_DEEPCORE.DISK_DRIVER", "local")
	dialector := sqlite.Open(":memory:")
	if dsn := os.Getenv("FLOQEX_TEST_IMAGE_DATASET_POSTGRES_DSN"); dsn != "" {
		dialector = postgres.Open(dsn)
	}
	db, err := gorm.Open(dialector, &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	oldDB, oldNode, oldGRPC := database.DB, snowflake.Node, appgrpc.Connection
	database.DB = db
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() {
		database.DB, snowflake.Node, appgrpc.Connection = oldDB, oldNode, oldGRPC
		conn.Close()
	})
	if err := db.AutoMigrate(&core_dataset.CoreDataset{}, &core_dataset.DatasetImage{}, &core_dataset.ImageIndexJob{},
		&upload_storage.UploadStorage{}, &core_provider.CoreProvider{}, &core_provider_model.CoreProviderModel{}); err != nil {
		t.Fatal(err)
	}
	fake := &imageRPCFixture{fail: true}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	pb.RegisterDatasetServiceServer(server, fake)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	remote, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	appgrpc.Connection = remote
	t.Cleanup(func() { remote.Close() })

	ctx := t.Context()
	const space, foreignSpace, owner = "100", "200", "42"
	provider := core_provider.CoreProvider{
		WorkspaceId: space, ProviderName: constant.DASHSCOPE, IsAvailable: true,
		SecretConfigData: map[string]any{"host": "https://example.invalid", "secret_key": "test-key"},
	}
	if err := db.Create(&provider).Error; err != nil {
		t.Fatal(err)
	}
	model := core_provider_model.CoreProviderModel{
		ProviderId: provider.ID, ModelType: constant.MultimodalEmbedding, ModelName: "qwen3-vl-embedding", IsAvailable: true,
		ConfigsData: map[string]any{"dimension": 2560},
	}
	if err := db.Create(&model).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := dataset.CreateImageDataset(ctx, foreignSpace, owner, "图库", "", provider.ID, model.ID); !errors.Is(err, dataset.ErrImageModelUnavailable) {
		t.Fatalf("foreign model resolved: %v", err)
	}
	lib, err := dataset.CreateImageDataset(ctx, space, owner, "图库", "", provider.ID, model.ID)
	if err != nil || lib.DatasetType != core_dataset.DatasetTypeImage || len(lib.ImageProfileFingerprint) != 64 {
		t.Fatalf("image library = %+v, err = %v", lib, err)
	}
	if err := dataset.ValidateDatasetSetting(lib); !errors.Is(err, exceptions.ErrInvalidArgument) {
		t.Fatalf("accepted image library settings via text path: %v", err)
	}

	var graphic bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&graphic, img); err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/original.png"
	if err := os.WriteFile(path, graphic.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	mimeType, hash := "image/png", "test-etag"
	upload := upload_storage.UploadStorage{WorkspaceId: space, UserId: ptr(owner), Type: "datasets",
		UploadFile: extractor.UploadFile{Path: path, MimeType: &mimeType, Name: "original.png", Extension: "png", FileSize: int64(graphic.Len()), Hash: &hash}}
	if err := db.Create(&upload).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := dataset.AddImage(ctx, space, "99", lib.ID, upload.ID); !errors.Is(err, exceptions.ErrCoreUploadStorageNotReady) {
		t.Fatalf("foreign upload owner accepted: %v", err)
	}
	if _, err := dataset.AddImage(ctx, foreignSpace, owner, lib.ID, upload.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("foreign library accepted: %v", err)
	}
	item, err := dataset.AddImage(ctx, space, owner, lib.ID, upload.ID)
	if err != nil || item.Status != dataset.ImageStatusPending {
		t.Fatalf("enqueue = %+v, err = %v", item, err)
	}
	if same, err := dataset.AddImage(ctx, space, owner, lib.ID, upload.ID); err != nil || item.ID != same.ID {
		t.Fatalf("duplicate import = %+v, err = %v", same, err)
	}

	if err := db.Model(&upload).Update("archived_at", time.Now().UTC()).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := dataset.AddImage(ctx, space, owner, lib.ID, upload.ID); !errors.Is(err, exceptions.ErrCoreUploadStorageNotReady) {
		t.Fatalf("archived original was reimported: %v", err)
	}
	content, err := dataset.GetImageContent(ctx, space, lib.ID, item.ID)
	if err != nil || content.MIMEType != mimeType || !bytes.Equal(content.Data, graphic.Bytes()) {
		t.Fatalf("linked archived original unavailable: %v", err)
	}
	if _, err := dataset.GetImageContent(ctx, foreignSpace, lib.ID, item.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("foreign preview accepted: %v", err)
	}

	// Simulate an indexing worker that stopped after it claimed this job.
	// The API state survives and the expired lease can be claimed on startup.
	if err := db.Model(&core_dataset.ImageIndexJob{}).Where("image_id = ? AND kind = ?", item.ID, "index").
		UpdateColumns(map[string]any{
			"lease_token": "stopped-worker", "lease_until": time.Now().UTC().Add(-time.Minute), "attempts": 1,
		}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&item).UpdateColumn("status", dataset.ImageStatusIndexing).Error; err != nil {
		t.Fatal(err)
	}

	workerCtx, stop := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		dataset.RunImageIndexWorker(workerCtx)
	}()
	t.Cleanup(func() { stop(); <-workerDone })
	waitImage := func(want string) dataset.DatasetImage {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			items, total, err := dataset.ListImages(ctx, space, lib.ID, 24, 0)
			if err != nil || total != 1 || len(items) != 1 {
				t.Fatalf("read image: count = %d, err = %v", total, err)
			}
			if items[0].Status == want {
				return items[0]
			}
		}
		t.Fatalf("worker did not transition image to %s", want)
		return dataset.DatasetImage{}
	}
	if failed := waitImage(dataset.ImageStatusFailed); failed.Error == "" {
		t.Fatal("missing user-safe failure")
	}
	fake.mu.Lock()
	fake.fail = false
	fake.mu.Unlock()
	if err := dataset.RetryImage(ctx, space, lib.ID, item.ID); err != nil {
		t.Fatal(err)
	}
	ready := waitImage(dataset.ImageStatusReady)
	if ready.Version != 2 {
		t.Fatalf("retried index version = %d", ready.Version)
	}
	fake.mu.Lock()
	fake.hits = []*pb.ImageHit{
		{ImageId: item.ID, Version: "1", Score: .99},
		{ImageId: "123", Version: "2", Score: .92},
		{ImageId: item.ID, Version: "2", Score: .80},
	}
	fake.mu.Unlock()

	search := func(text string, picture *pb.ImageBytes, want int) []dataset.ImageHit {
		t.Helper()
		hits, err := dataset.SearchImages(ctx, space, lib.ID, text, picture, 0, nil)
		if err != nil || len(hits) != want {
			t.Fatalf("search returned %d hits, want %d, err = %v", len(hits), want, err)
		}
		return hits
	}
	hits := search("红色方块", nil, 1)
	if hits[0].Score != .80 {
		t.Fatalf("stale image result won: %+v", hits[0])
	}
	search("", &pb.ImageBytes{Data: graphic.Bytes(), MimeType: mimeType}, 1)
	if _, err := dataset.OpenSelectedImage(ctx, space, lib.ID, hits[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := dataset.SearchImages(ctx, space, lib.ID, "红色方块", &pb.ImageBytes{Data: graphic.Bytes()}, 1, nil); !errors.Is(err, exceptions.ErrInvalidArgument) {
		t.Fatalf("dual query accepted: %v", err)
	}
	if _, err := dataset.SearchImages(ctx, space, lib.ID, "", &pb.ImageBytes{Data: []byte("bogus"), MimeType: mimeType}, 1, nil); !errors.Is(err, dataset.ErrImageInvalid) {
		t.Fatalf("invalid image accepted: %v", err)
	}
	if err := db.Model(&model).UpdateColumn("configs", []byte(`{"dimension":1024}`)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := dataset.SearchImages(ctx, space, lib.ID, "红色方块", nil, 1, nil); !errors.Is(err, dataset.ErrImageProfileChanged) {
		t.Fatalf("profile drift ignored: %v", err)
	}
	if err := db.Model(&model).UpdateColumn("configs", []byte(`{"dimension":2560}`)).Error; err != nil {
		t.Fatal(err)
	}
	if err := dataset.SetImageEnabled(ctx, space, lib.ID, item.ID, false); err != nil {
		t.Fatal(err)
	}
	search("红色方块", nil, 0)
	if _, err := dataset.OpenSelectedImage(ctx, space, lib.ID, hits[0]); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("disabled hit was opened: %v", err)
	}
	if err := dataset.SetImageEnabled(ctx, space, lib.ID, item.ID, true); err != nil {
		t.Fatal(err)
	}
	if reenabled := waitImage(dataset.ImageStatusReady); reenabled.Version != 3 {
		t.Fatalf("re-enabled version = %d", reenabled.Version)
	}
	search("红色方块", nil, 0)
	if err := dataset.DeleteImage(ctx, space, lib.ID, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := dataset.GetImageContent(ctx, space, lib.ID, item.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted image opened: %v", err)
	}
	if err := dataset.DeleteDataset(lib); err != nil {
		t.Fatal(err)
	}
	if _, _, err := dataset.ListImages(ctx, space, lib.ID, 24, 0); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted library still visible: %v", err)
	}
	var remaining int64
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if err := db.Model(&core_dataset.ImageIndexJob{}).Count(&remaining).Error; err != nil {
			t.Fatal(err)
		}
		if remaining == 0 {
			break
		}
	}
	if remaining != 0 {
		t.Fatalf("unfinished image cleanup jobs = %d", remaining)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	deleted := make(map[string]bool)
	for _, id := range fake.deleted {
		deleted[id] = true
	}
	for _, id := range []string{item.ID + ":1", item.ID + ":2", item.ID + ":3", ":"} {
		if !deleted[id] {
			t.Fatalf("missing durable cleanup for %s from %v", id, fake.deleted)
		}
	}
	if len(fake.queries) != 4 || fake.queries[0] != "红色方块" || fake.queries[1] != "image/png" {
		t.Fatalf("queries = %v", fake.queries)
	}
}

func ptr[T any](value T) *T { return &value }
