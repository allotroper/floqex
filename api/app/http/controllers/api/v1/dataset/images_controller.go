package dataset

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/response"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	svc "github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"golang.org/x/image/draw"
	"gorm.io/gorm"
)

func (con *DatasetController) Get(c *gin.Context) {
	if !validateImagePath(c, false) {
		return
	}
	dataset, err := svc.GetDataset(c.Param("dataset_id"))
	if err != nil {
		response.Error(c, err)
		return
	}
	if dataset.ID == "" || dataset.WorkspaceId != c.Param("workspace_id") {
		response.Abort404(c)
		return
	}
	if dataset.DatasetType == "" {
		dataset.DatasetType = "document"
	}
	response.Data(c, gin.H{"dataset": dataset})
}

func bindImageJSON(c *gin.Context, target any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if err := c.ShouldBindJSON(target); err != nil {
		response.Error(c, exceptions.ErrInvalidArgument)
		return false
	}
	return true
}

func validateImagePath(c *gin.Context, item bool) bool {
	if !snowflake.IsSnowflakeID(c.Param("dataset_id")) || item && !snowflake.IsSnowflakeID(c.Param("image_id")) {
		response.Error(c, exceptions.ErrInvalidArgument)
		return false
	}
	return true
}

func respondImageError(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, exceptions.ErrCoreDatasetNotFound) {
		response.Abort404(c)
		return
	}
	response.Error(c, err)
}

func (con *DatasetController) ImageStore(c *gin.Context) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ProviderID  string `json:"embedding_provider_id"`
		ModelID     string `json:"embedding_provider_model_id"`
	}
	if !bindImageJSON(c, &body) {
		return
	}
	if !snowflake.IsSnowflakeID(body.ProviderID) || !snowflake.IsSnowflakeID(body.ModelID) {
		response.Error(c, exceptions.ErrInvalidArgument)
		return
	}
	dataset, err := svc.CreateImageDataset(c.Request.Context(), c.Param("workspace_id"), auth.CurrentUID(c), body.Name, body.Description, body.ProviderID, body.ModelID)
	if err != nil {
		respondImageError(c, err)
		return
	}
	response.Created(c, gin.H{"dataset": dataset})
}

func (con *DatasetController) ListImages(c *gin.Context) {
	if !validateImagePath(c, false) {
		return
	}
	page, pageErr := strconv.Atoi(c.DefaultQuery("page", "1"))
	const size = 24
	if pageErr != nil || page < 1 || page > 1_000_000 {
		response.Error(c, exceptions.ErrInvalidArgument)
		return
	}
	items, total, err := svc.ListImages(c.Request.Context(), c.Param("workspace_id"), c.Param("dataset_id"), size, (page-1)*size)
	if err != nil {
		respondImageError(c, err)
		return
	}
	if items == nil {
		items = []svc.DatasetImage{}
	}
	response.Data(c, gin.H{"images": items, "total": total, "page_size": size})
}

func (con *DatasetController) AddImage(c *gin.Context) {
	if !validateImagePath(c, false) {
		return
	}
	var body struct {
		UploadID string `json:"upload_id"`
	}
	if !bindImageJSON(c, &body) {
		return
	}
	if !snowflake.IsSnowflakeID(body.UploadID) {
		response.Error(c, exceptions.ErrInvalidArgument)
		return
	}
	item, err := svc.AddImage(c.Request.Context(), c.Param("workspace_id"), auth.CurrentUID(c), c.Param("dataset_id"), body.UploadID)
	if err != nil {
		respondImageError(c, err)
		return
	}
	response.Created(c, gin.H{"image": item})
}

func (con *DatasetController) ImageContent(c *gin.Context) {
	if !validateImagePath(c, true) {
		return
	}
	result, err := svc.GetImageContent(c.Request.Context(), c.Param("workspace_id"), c.Param("dataset_id"), c.Param("image_id"))
	if err != nil {
		respondImageError(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": result.Name}))
	if c.Query("size") == "thumbnail" {
		thumbnail, err := imageThumbnail(c.Request.Context(), result.Data)
		if err != nil {
			response.Abort500(c, "无法生成缩略图")
			return
		}
		c.Header("Content-Disposition", "inline")
		c.Data(http.StatusOK, "image/png", thumbnail)
		return
	}
	c.Data(http.StatusOK, result.MIMEType, result.Data)
}

var thumbnailSlots = make(chan struct{}, 2)

func imageThumbnail(ctx context.Context, body []byte) ([]byte, error) {
	select {
	case thumbnailSlots <- struct{}{}:
		defer func() { <-thumbnailSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	original, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	width, height := original.Bounds().Dx(), original.Bounds().Dy()
	var preview image.Image = original
	if edge := max(width, height); edge > 320 {
		small := image.NewNRGBA(image.Rect(0, 0, max(1, width*320/edge), max(1, height*320/edge)))
		draw.ApproxBiLinear.Scale(small, small.Bounds(), original, original.Bounds(), draw.Src, nil)
		preview = small
	}
	var output bytes.Buffer
	err = png.Encode(&output, preview)
	return output.Bytes(), err
}

func (con *DatasetController) SetImageEnabled(c *gin.Context) {
	if !validateImagePath(c, true) {
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !bindImageJSON(c, &body) {
		return
	}
	if body.Enabled == nil {
		response.Error(c, exceptions.ErrInvalidArgument)
		return
	}
	err := svc.SetImageEnabled(c.Request.Context(), c.Param("workspace_id"), c.Param("dataset_id"), c.Param("image_id"), *body.Enabled)
	if err != nil {
		respondImageError(c, err)
		return
	}
	response.Success(c)
}

func (con *DatasetController) RetryImage(c *gin.Context) {
	if !validateImagePath(c, true) {
		return
	}
	if err := svc.RetryImage(c.Request.Context(), c.Param("workspace_id"), c.Param("dataset_id"), c.Param("image_id")); err != nil {
		respondImageError(c, err)
		return
	}
	response.Success(c)
}

func (con *DatasetController) DeleteImage(c *gin.Context) {
	if !validateImagePath(c, true) {
		return
	}
	if err := svc.DeleteImage(c.Request.Context(), c.Param("workspace_id"), c.Param("dataset_id"), c.Param("image_id")); err != nil {
		respondImageError(c, err)
		return
	}
	response.Success(c)
}

func (con *DatasetController) ImageHitTesting(c *gin.Context) {
	if !validateImagePath(c, false) {
		return
	}
	text, photo, topK, threshold, err := readImageQuery(c)
	if err != nil {
		response.Error(c, err)
		return
	}
	hits, err := svc.SearchImages(c.Request.Context(), c.Param("workspace_id"), c.Param("dataset_id"), text, photo, topK, threshold)
	if err != nil {
		respondImageError(c, err)
		return
	}
	if hits == nil {
		hits = []svc.ImageHit{}
	}
	response.Data(c, gin.H{"results": hits})
}

func readImageQuery(c *gin.Context) (string, *datasetpb.ImageBytes, int, *float64, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, svc.MaxImageBytes+(64<<10))
	form, err := c.Request.MultipartReader()
	if err != nil {
		return "", nil, 0, nil, errors.New("请提交文字或一张查询图片")
	}
	fields := make(map[string]string, 3)
	var photo *datasetpb.ImageBytes
	for {
		part, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", nil, 0, nil, exceptions.ErrInvalidArgument
		}
		name := part.FormName()
		if name == "image" {
			if photo != nil || part.FileName() == "" {
				return "", nil, 0, nil, exceptions.ErrInvalidArgument
			}
			raw, err := io.ReadAll(io.LimitReader(part, svc.MaxImageBytes+1))
			if err != nil || len(raw) == 0 || len(raw) > svc.MaxImageBytes {
				return "", nil, 0, nil, errors.New("请选择一张不超过 5 MiB 的图片")
			}
			photo = &datasetpb.ImageBytes{MimeType: http.DetectContentType(raw), Data: raw}
			continue
		}
		_, duplicate := fields[name]
		if duplicate || part.FileName() != "" || (name != "text" && name != "top_k" && name != "score_threshold") {
			return "", nil, 0, nil, exceptions.ErrInvalidArgument
		}
		const fieldLimit = 16 << 10
		raw, err := io.ReadAll(io.LimitReader(part, fieldLimit+1))
		if err != nil || len(raw) > fieldLimit {
			return "", nil, 0, nil, exceptions.ErrInvalidArgument
		}
		fields[name] = strings.TrimSpace(string(raw))
	}
	topK := svc.DefaultImageSearchTopK
	if raw, exists := fields["top_k"]; exists {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > svc.MaxImageSearchTopK {
			return "", nil, 0, nil, errors.New("Top K 须为 1 至 20 的整数")
		}
		topK = n
	}
	var threshold *float64
	if raw, exists := fields["score_threshold"]; exists {
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil || !(n >= 0 && n <= 1) {
			return "", nil, 0, nil, errors.New("相似度阈值须在 0 至 1 范围内")
		}
		threshold = &n
	}
	if (fields["text"] != "") == (photo != nil) {
		return "", nil, 0, nil, errors.New("请选择文字或一张图片进行查询")
	}
	return fields["text"], photo, topK, threshold, nil
}
