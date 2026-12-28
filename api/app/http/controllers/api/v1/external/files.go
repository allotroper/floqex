package external

import (
	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/attachments"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/gin-gonic/gin"
)

func uploadFile(c *gin.Context, p apikey.Principal) {
	controller.Receive(c, fileScope(c, p))
}

func checkFile(c *gin.Context, p apikey.Principal) {
	controller.Check(c, fileScope(c, p))
}

func fileScope(c *gin.Context, p apikey.Principal) attachments.Scope {
	return attachments.Scope{WorkspaceID: p.WorkspaceID, AppID: c.Param("app_id"), Origin: harness.OriginAPI, ActorID: p.KeyID}
}
