package external

import (
	"errors"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	"github.com/gin-gonic/gin"
)

func decide(c *gin.Context, p apikey.Principal) {
	// External callers cannot remember approvals or change tool arguments.
	var input struct {
		CommandID        string `json:"command_id"`
		ExpectedRevision int64  `json:"expected_revision"`
		Decision         string `json:"decision"`
	}
	if !read(c, &input) {
		return
	}
	s, err := harness.NewAgentService(db(c), nil)
	if err != nil {
		runError(c, err)
		return
	}
	id := c.Param("run_id")
	result, err := s.DecideAPI(c.Request.Context(), p, c.Param("app_id"), id, c.Param("approval_id"), harness.Decision{
		CommandID: input.CommandID, ExpectedRevision: input.ExpectedRevision, Decision: input.Decision,
	})
	switch {
	case errors.Is(err, harness.ErrAdminApproval):
		response.Abort403(c, "此工具需要工作空间管理员或所有者在「待我审批」中处理")
	case errors.Is(err, harness.ErrInvalid):
		reject(c, http.StatusUnprocessableEntity, "请检查 command_id、expected_revision 和 decision")
	case errors.Is(err, harness.ErrConflict):
		reject(c, http.StatusConflict, "审批已处理、已失效或命令冲突，请查询原运行记录")
	case err != nil:
		runError(c, err)
	default:
		if result.Status == rt.Approved && resumeStream(c, p, s, apikey.ScopeRunsApprove) {
			return
		}
		response.Data(c, gin.H{"run_id": id, "approval_id": result.ID, "status": result.Status})
	}
}
