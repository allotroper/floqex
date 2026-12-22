package harness

import (
	"encoding/json"
	"errors"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"gorm.io/gorm"
)

type APIMCPError struct {
	ToolName string `json:"tool_name"`
	mcpclient.ErrorDetail
}

// Failure receipts are private to the original API run. They are written in
// finish's fenced transaction and never become successful checkpoints.
type failureReceipt struct {
	Detail *mcpclient.ErrorDetail `json:"mcp_error_v1"`
}

func mcpFailureReceipt(run model.Run, err error) json.RawMessage {
	if run.Origin != model.OriginAPI {
		return nil
	}
	detail, ok := mcpclient.ServerResponse(err)
	if !ok {
		return nil
	}
	data, _ := json.Marshal(failureReceipt{Detail: &detail})
	return data
}

func (r *APIResult) loadMCPError(db *gorm.DB, scope model.Scope) error {
	if !((r.Status == Failed && (r.ErrorCode == "mcp_error" || r.ErrorCode == "mcp_unavailable")) ||
		(r.Status == NeedsReconciliation && r.ErrorCode == "write_unconfirmed")) {
		return nil
	}
	// Parallel siblings can finish in any order. Only the event that closed
	// this exact run may supply a diagnostic. The tool name is server-owned.
	var row struct{ Receipt, ToolName string }
	err := db.Table("harness_runs AS r").Select("o.receipt, i.tool_name").
		Joins("JOIN harness_events AS e ON e.run_id=r.id AND e.seq=r.revision AND e.status=r.status AND e.error_code=r.error_code").
		Joins("JOIN harness_steps AS s ON s.run_id=r.id AND s.id=e.step_id AND s.kind=? AND s.status=r.status", mcpStep).
		Joins("JOIN harness_operations AS o ON o.step_id=s.id AND o.status=s.status").
		Joins("JOIN tool_invocations AS i ON i.step_id=s.id AND i.run_id=r.id AND i.workspace_id=r.workspace_id AND i.app_id=r.app_id").
		Where("r.origin=? AND r.id=? AND r.workspace_id=? AND r.user_id=? AND r.app_id=?", model.OriginAPI, r.RunID, scope.WorkspaceID, scope.UserID, scope.AppID).
		Where("r.status=? AND r.error_code=? AND e.type=?", r.Status, r.ErrorCode, "run."+r.Status).
		Where("i.engine=? AND i.auth_mode=? AND i.dispatch_state=s.status", engine, "service").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var receipt failureReceipt
	if json.Unmarshal([]byte(row.Receipt), &receipt) == nil && receipt.Detail != nil && receipt.Detail.Message != "" {
		r.APIMCPError = &APIMCPError{ToolName: row.ToolName, ErrorDetail: *receipt.Detail}
	}
	return nil
}
