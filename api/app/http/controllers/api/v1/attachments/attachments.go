package attachments

import (
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/harness"
	service "github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

func scope(c *gin.Context) service.Scope {
	return service.Scope{WorkspaceID: c.Param("workspace_id"), AppID: c.Param("app_id"), ActorID: auth.CurrentUID(c)}
}

func Upload(c *gin.Context) { Receive(c, scope(c)) }

func CheckUpload(c *gin.Context) { Check(c, scope(c)) }
func Check(c *gin.Context, s service.Scope) {
	c.Header("Cache-Control", "private, no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var input struct {
		Origin string `json:"origin"`
		service.UploadCheck
	}
	if c.ShouldBindJSON(&input) != nil {
		reject(c, service.ErrInvalid)
		return
	}
	if s.Origin == harness.OriginAPI {
		if input.Origin != "" {
			reject(c, service.ErrInvalid)
			return
		}
	} else {
		if input.Origin != harness.OriginDebug && input.Origin != harness.OriginPlaza {
			reject(c, service.ErrInvalid)
			return
		}
		s.Origin = input.Origin
	}
	found, err := service.CheckUpload(c.Request.Context(), database.DB, s, input.UploadCheck)
	if err != nil {
		reject(c, err)
		return
	}
	response.Data(c, gin.H{"attachment": found})
}

func Receive(c *gin.Context, s service.Scope) {
	c.Header("Cache-Control", "private, no-store")
	limits := service.LimitsForFiles(database.DB.WithContext(c.Request.Context()))
	if limits == nil {
		reject(c, service.ErrUnavailable)
		return
	}
	limit := max(limits.MaxBytes, service.MaxBytes)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit+(64<<10))
	var file upload
	defer func() {
		if file.body != nil {
			file.body.Close()
		}
	}()
	err := parts(c, &s, &file, limit)
	if err != nil {
		reject(c, err)
		return
	}
	view, err := file.body.Upload(c.Request.Context(), database.DB, s, file.name, file.declared)
	if err != nil {
		reject(c, err)
		return
	}
	response.Data(c, view)
}

type upload struct {
	name, declared string
	body           *service.Staged
}

func parts(c *gin.Context, s *service.Scope, file *upload, limit int64) error {
	reader, err := c.Request.MultipartReader()
	if err != nil {
		return service.ErrInvalid
	}
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return malformed(err)
		}
		switch part.FormName() {
		case "origin":
			if s.Origin != "" || part.FileName() != "" {
				return service.ErrInvalid
			}
			origin, err := io.ReadAll(io.LimitReader(part, 16))
			if err != nil {
				return malformed(err)
			}
			if string(origin) != harness.OriginDebug && string(origin) != harness.OriginPlaza {
				return service.ErrInvalid
			}
			s.Origin = string(origin)
		case "file":
			if file.body != nil || part.FileName() == "" {
				return service.ErrInvalid
			}
			file.name, file.declared = part.FileName(), part.Header.Get("Content-Type")
			file.body, err = service.Stage(part, limit)
			if err != nil {
				return malformed(err)
			}

		default:
			return service.ErrInvalid
		}
	}
	if file.body == nil || s.Origin == "" {
		return service.ErrInvalid
	}
	return nil
}

func malformed(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.Is(err, service.ErrUnavailable) {
		return service.ErrUnavailable
	}
	if errors.Is(err, service.ErrTooLarge) || errors.As(err, &tooLarge) {
		return service.ErrTooLarge
	}
	return service.ErrInvalid
}

func Preview(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	body, view, err := service.Content(c.Request.Context(), database.DB, scope(c), c.Param("file_id"))
	if err != nil {
		reject(c, err)
		return
	}
	if view.Type == "document" || view.Type == "file" {
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": view.Name}))
		c.Data(http.StatusOK, "application/octet-stream", body)
		return
	}
	c.Data(http.StatusOK, view.MimeType, body)
}

func reject(c *gin.Context, err error) {
	if service.Status(err) == http.StatusInternalServerError {
		err = service.ErrUnavailable
	}
	c.AbortWithStatusJSON(service.Status(err), gin.H{"status": 1, "message": err.Error()})
}
