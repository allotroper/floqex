package routes

import (
	"github.com/gin-gonic/gin"
)

type V1Router struct{}

func (s *V1Router) InitV1Router(Router *gin.RouterGroup) {
	_ = Router.Group("/")
	{

	}
}
