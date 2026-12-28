package external

import (
	"encoding/json"
	"errors"
	"strconv"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	"gorm.io/gorm"
)

// Legacy workers cannot safely interpret a request with attachments. Nest
// the full request so they reject it on the missing top-level conversation.
type attachmentJob struct {
	Images *Request `json:"image_request_v1,omitempty"`
	Files  *Request `json:"file_request_v2,omitempty"`
}

func enqueueWorkflow(db *gorm.DB, req *model.WorkflowRequest, in Request) error {
	if req.VersionID == nil || *req.VersionID == "" {
		return ErrConfiguration
	}
	in.RequestID = ""
	var body any = in
	if in.Attachments.HasFiles() {
		body = attachmentJob{Files: &in}
	} else if len(in.Attachments) > 0 {
		body = attachmentJob{Images: &in}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	run := model.WorkflowRun{
		ID: req.RunID, WorkspaceID: req.WorkspaceID, AppID: req.AppID, KeyID: req.KeyID,
		VersionID: *req.VersionID, ConversationID: req.ConversationID, Payload: string(payload), Status: harness.Queued,
	}
	return db.Create(&run).Error
}

// WorkflowResult is called after authenticating runs:read. Re-publishing in
// another response mode does not change ownership of a previous submission.
func WorkflowResult(db *gorm.DB, p apikey.Principal, appID, runID string) (Answer, error) {
	n, err := strconv.ParseInt(runID, 10, 64)
	if p.AppMode != core_app.AppModeWorkflow || err != nil || n <= 0 || strconv.FormatInt(n, 10) != runID {
		return Answer{}, apikey.ErrDenied
	}
	var out Answer
	err = db.Model(&model.WorkflowRun{}).
		Select("id AS run_id, conversation_id, status, answer, error_code").
		Where("id=? AND workspace_id=? AND app_id=? AND key_id=?", runID, p.WorkspaceID, appID, p.KeyID).Take(&out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Answer{}, apikey.ErrDenied
	}
	return out, err
}
