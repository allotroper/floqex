package meta

import (
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/version"
	"github.com/gin-gonic/gin"
)

type MetaController struct{}

func (ctrl *MetaController) About(c *gin.Context) {
	response.Data(c, gin.H{
		"version":    version.Version,
		"github_url": version.GitHubURL,
	})
}
