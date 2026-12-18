package agent

import (
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/gin-gonic/gin"
)

func ListSkillGrants(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	s := service(c)
	if s == nil {
		return
	}
	rows, err := s.SkillGrants(c.Request.Context(), scope(c), c.Query("conversation_id"))
	if err != nil {
		failure(c, err)
		return
	}
	response.Data(c, gin.H{"items": rows})
}

func RevokeSkillGrant(c *gin.Context) {
	s := service(c)
	if s == nil {
		return
	}
	if err := s.RevokeSkillGrant(c.Request.Context(), scope(c), c.Query("id")); err != nil {
		failure(c, err)
		return
	}
	response.Data(c, gin.H{})
}

func RevokeSkillScripts(c *gin.Context) {
	s := service(c)
	if s == nil {
		return
	}
	actor := scope(c)
	if err := s.RevokeSkillScripts(c.Request.Context(), actor.WorkspaceID, actor.UserID, c.Param("id")); err != nil {
		failure(c, err)
		return
	}
	response.Data(c, gin.H{})
}
