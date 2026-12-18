package agent

import (
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/gin-gonic/gin"
)

func Approvals(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	s := service(c)
	if s == nil {
		return
	}
	actor := scope(c)
	items, err := s.Approvals(c.Request.Context(), actor.WorkspaceID, actor.UserID)
	if err != nil {
		failure(c, err)
		return
	}
	response.Data(c, gin.H{"items": items})
}

func Decide(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var input harness.Decision
	if !read(c, &input) {
		return
	}
	s := service(c)
	if s == nil {
		return
	}
	actor := scope(c)
	result, err := s.Decide(c.Request.Context(), actor.WorkspaceID, actor.UserID, c.Param("id"), input)
	if err != nil {
		failure(c, err)
		return
	}
	response.Data(c, result)
}
