package v1_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/requests/api/v1/app"
	"github.com/allotroper/floqex/api/app/http/requests/api/v1/plaza"
	"github.com/gin-gonic/gin"
)

// Provider credentials must be resolved against the workspace checked by
// middleware, including when the request body contains extra ID fields.
func TestWorkflowModelScope(t *testing.T) {
	for _, dst := range []any{&app.SaveAppWorkflowRequest{}, &app.RunAppWorkflowRequest{}, &plaza.RunReleasedAppRequest{}} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Params = gin.Params{{Key: "workspace_id", Value: "1"}, {Key: "app_id", Value: "2"}}
		c.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"WorkspaceID":"3","AppID":"4","graph":{},"inputs":{},"query":"test"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		if err := requests.BindAll(c, dst); err != nil {
			t.Fatal(err)
		}
		var workspace, application string
		switch req := dst.(type) {
		case *app.SaveAppWorkflowRequest:
			workspace, application = req.WorkspaceID, req.AppID
		case *app.RunAppWorkflowRequest:
			workspace, application = req.WorkspaceID, req.AppID
		case *plaza.RunReleasedAppRequest:
			workspace, application = req.WorkspaceId, req.AppId
		}
		if workspace != "1" || application != "2" {
			t.Errorf("%T did not preserve the verified route IDs", dst)
		}
	}
}
