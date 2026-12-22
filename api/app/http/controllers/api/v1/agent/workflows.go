package agent

import (
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

func WorkflowCatalog(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	items, err := harnessconfig.WorkflowCatalog(database.DB.WithContext(c.Request.Context()), scope(c))
	if err != nil {
		failure(c, err)
		return
	}
	response.Data(c, gin.H{"items": items})
}

func ManualWorkflows(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	items, err := harnessconfig.ManualWorkflows(database.DB.WithContext(c.Request.Context()), scope(c))
	if err != nil {
		failure(c, err)
		return
	}
	response.Data(c, gin.H{"items": items})
}
