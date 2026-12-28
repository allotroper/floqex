package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness/files"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"gorm.io/gorm"
)

// NewRuntime registers the closed set of capabilities available to a private
// run. Operation IDs, ownership, storage keys and isolation settings are never
// taken from the payload. File steps only exchange JSON in this first runtime.
func NewRuntime(db *gorm.DB, storage *files.Service) (*Service, error) {
	if storage == nil {
		return nil, ErrInvalid
	}
	return New(db, runtimeTools(storage))
}

// SubmitPrivate uses the same allowlist as the worker. Submission only needs
// the effect declarations and cannot dispatch a tool or access object storage.
func SubmitPrivate(ctx context.Context, db *gorm.DB, scope model.Scope, requestID string, actions []Action) (model.Run, error) {
	s, err := New(db, runtimeTools(nil))
	if err != nil {
		return model.Run{}, err
	}
	return s.Submit(ctx, scope, requestID, actions)
}

func runtimeTools(storage *files.Service) map[string]Tool {
	return map[string]Tool{
		"file.write": {Effect: ExternalWrite, Execute: func(ctx context.Context, c Call) (json.RawMessage, error) {
			var input struct {
				Path    string          `json:"path"`
				Base    *int64          `json:"base_version"`
				Content json.RawMessage `json:"content"`
			}
			if decode(c.Input, &input) != nil || input.Base == nil {
				return nil, ErrInvalid
			}
			if input.Content == nil {
				input.Content = c.Previous
			}
			if input.Content == nil {
				return nil, ErrInvalid
			}
			f, err := storage.WithCommitGuard(c.beforeCommit).WriteOperation(ctx, c.fileScope(), c.OperationID, input.Path, *input.Base, input.Content)
			if err != nil {
				return nil, err
			}
			return json.Marshal(f)
		}, Lookup: func(ctx context.Context, c Call) (json.RawMessage, bool, error) {
			f, err := storage.Receipt(ctx, c.fileScope(), c.OperationID)
			if err != nil {
				return nil, false, err
			}
			raw, err := json.Marshal(f)
			return raw, err == nil, err
		}},
		"file.read": {Effect: ReadOnly, Execute: func(ctx context.Context, c Call) (json.RawMessage, error) {
			var input struct {
				Path    string `json:"path"`
				Version int64  `json:"version"`
			}
			if decode(c.Input, &input) != nil || input.Version <= 0 {
				return nil, ErrInvalid
			}
			_, body, err := storage.Read(ctx, c.fileScope(), input.Path, input.Version)
			return body, err
		}},
		"sandbox.python": {Effect: ReadOnly, Execute: func(ctx context.Context, c Call) (json.RawMessage, error) {
			var input struct {
				Code           string          `json:"code"`
				Args           json.RawMessage `json:"args"`
				TimeoutSeconds *int            `json:"timeout_seconds"`
			}
			if decode(c.Input, &input) != nil || strings.TrimSpace(input.Code) == "" {
				return nil, ErrInvalid
			}
			timeout := 30
			if input.TimeoutSeconds != nil {
				timeout = *input.TimeoutSeconds
			}
			if timeout <= 0 || timeout > 300 {
				return nil, ErrInvalid
			}
			if input.Args == nil {
				input.Args = c.Previous
			}
			// No network or persistent mounts: the only output of the sandbox
			// is a value. Committing a file requires a separate logged step.
			result, err := sandbox.Execute(ctx, sandbox.Request{Code: input.Code, ArgsJSON: input.Args, Timeout: time.Duration(timeout) * time.Second})
			return result.ResultJSON, err
		}},
	}
}

func (c Call) fileScope() files.Scope {
	return files.Scope{WorkspaceID: c.Scope.WorkspaceID, UserID: c.Scope.UserID, RunID: c.RunID}
}

func decode(raw json.RawMessage, dst any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}

// Only known refusals before an external write can be treated as a failure.
// A lost response after dispatch remains ambiguous.
func refused(err error) bool {
	for _, known := range []error{ErrDenied, ErrInvalid, files.ErrInvalidPath, files.ErrInvalidVersion, files.ErrTooLarge, files.ErrConflict, files.ErrInvalidScope} {
		if errors.Is(err, known) {
			return true
		}
	}
	return false
}

// Never persist or log provider responses, user input, file names or SQL errors.
func errorCode(err error) string {
	switch {
	case errors.Is(err, errFileRead):
		return "file_unavailable"
	case errors.Is(err, errFileToolsUnsupported):
		return "file_tools_unsupported"
	case errors.Is(err, errImageRead):
		return "image_unavailable"
	case errors.Is(err, errImageModel):
		return "image_model_error"
	case errors.Is(err, errWorkflowInput):
		return "workflow_input"
	case errors.Is(err, errWorkflow):
		return "workflow_failed"
	case errors.Is(err, errSkill):
		return "skill_unavailable"
	case errors.Is(err, mcp.ErrCredentialRequired):
		return "mcp_credentials_required"
	case errors.Is(err, mcp.ErrUnavailable), errors.Is(err, mcp.ErrDenied), errors.Is(err, mcp.ErrDisabled):
		return "mcp_unavailable"
	case errors.Is(err, mcp.ErrInvalid), errors.Is(err, mcp.ErrUpstream):
		return "mcp_error"
	case errors.Is(err, errBudget):
		return "budget_exceeded"
	case errors.Is(err, errModel):
		return "model_error"
	case errors.Is(err, errAction):
		return "invalid_action"
	case errors.Is(err, ErrDenied):
		return "access_denied"
	case errors.Is(err, ErrCheckpoint):
		return "invalid_checkpoint"
	case errors.Is(err, ErrLeaseLost):
		return "lease_lost"
	case errors.Is(err, sandbox.ErrUnavailable):
		return "sandbox_unavailable"
	case errors.Is(err, sandbox.ErrCleanup):
		return "sandbox_cleanup"
	case errors.Is(err, sandbox.ErrExecution):
		return "script_failed"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, files.ErrConflict):
		return "file_conflict"
	case errors.Is(err, files.ErrIntegrity):
		return "file_integrity"
	case errors.Is(err, files.ErrNotFound):
		return "file_not_found"
	case errors.Is(err, sandbox.ErrOutputLimit) || errors.Is(err, files.ErrTooLarge):
		return "size_limit"
	case refused(err) || errors.Is(err, sandbox.ErrInvalidRequest):
		return "invalid_input"
	default:
		return "step_error"
	}
}
