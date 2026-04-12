package attach

import (
	"github.com/gin-gonic/gin"
	"path/filepath"
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/attach"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/storage"
)

type UploadController struct {
	controllers.BaseController
}

func (u *UploadController) Image(c *gin.Context) {
	f, err := c.FormFile("file")
	if err != nil {
		response.Abort500(c)
		return
	}

	src, err := f.Open()
	if err != nil {
		response.Abort500(c)
		return
	}

	uid := auth.CurrentUID(c)

	image, err := attach.UploadImage(uid, &src, filepath.Ext(f.Filename))
	if err != nil {
		response.Abort500(c)
		return
	}

	response.Data(c, gin.H{
		"path": storage.Disk("minio").Url(image),
	})
}
