package workflow

import (
	"github.com/gin-gonic/gin"
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/workflow"
)

type NodeObjectController struct {
	controllers.BaseController
}

func (con *NodeObjectController) Show(c *gin.Context) {
	response.Data(c, workflow.GetNodeObjects())
}
