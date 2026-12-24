package external

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/core_app"
	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Request struct {
	Attachments    attachments.Inputs `json:"attachments,omitempty"`
	Query          string             `json:"query"`
	RequestID      string             `json:"request_id"`
	ConversationID string             `json:"conversation_id"`
	Inputs         json.RawMessage    `json:"inputs,omitempty"`
}

type Answer struct {
	IncludeSteps         *bool                 `json:"include_steps,omitempty" gorm:"-"`
	Steps                []harness.StepContent `json:"steps,omitempty" gorm:"-"`
	RunID                string                `json:"run_id"`
	Status               string                `json:"status"`
	ConversationID       string                `json:"conversation_id,omitempty"`
	Answer               string                `json:"answer,omitempty"`
	ErrorCode            string                `json:"error_code,omitempty"`
	*harness.APIMCPError `gorm:"-"`
	Async                bool                  `json:"-"`
	Approvals            []harness.APIApproval `json:"approvals,omitempty" gorm:"-"`
}

// The immutable release that actually executes chooses whether to call Start.
// No caller-provided flag or earlier catalog lookup can override that choice.
type Stream interface {
	Start(runID, conversationID string) error
	Delta(text string) error
}

// Keep legacy progress negotiation separate from the published response policy.
func HarnessStream(stream Stream) harness.APIStream {
	if stream == nil {
		return harness.APIStream{}
	}
	out := harness.APIStream{Start: stream.Start, Delta: stream.Delta}
	if detailed, ok := stream.(interface {
		Configure(bool)
		Event(harness.RunEvent) error
	}); ok {
		out.Configure, out.Event = detailed.Configure, detailed.Event
	}
	if steps, ok := stream.(interface{ StepProgress() func(int) error }); ok {
		out.Progress = steps.StepProgress()
	}
	return out
}

var ErrRun = errors.New("external: agent failed or returned no answer")

func Run(ctx context.Context, db *gorm.DB, p apikey.Principal, appID string, in Request, stream Stream) (Answer, error) {
	if in.Attachments.HasDocuments() {
		return Answer{}, InputError("外部 API 暂只接受图片附件")
	}
	if strings.TrimSpace(in.Query) == "" && len(in.Attachments) == 0 || len(in.Query) > 32<<10 || strings.ContainsRune(in.Query, 0) {
		return Answer{}, InputError("请提交问题或图片，query 不能含空字符或超过 32 KiB")
	}
	if !ValidConversation(in.ConversationID) {
		return Answer{}, InputError("conversation_id 应为正整数字符串")
	}
	if len(in.RequestID) > 128 || strings.TrimSpace(in.RequestID) != in.RequestID ||
		strings.ContainsRune(in.RequestID, 0) || !utf8.ValidString(in.RequestID) {
		return Answer{}, InputError("request_id 最多 128 字节，不能含空字符或首尾空白")
	}
	switch p.AppMode {
	case core_app.AppModeWorkflow:
		return runWorkflow(ctx, db, p, appID, in, stream)
	case core_app.AppModeHarness:
		if len(in.Inputs) > 0 {
			return Answer{}, InputError("Agent 不接受 inputs，请使用 query 和可选的 conversation_id、request_id")
		}
		if in.RequestID == "" {
			in.RequestID = uuid.NewString()
		}
		s, err := harness.NewAgentService(db, nil)
		if err != nil {
			return Answer{}, err
		}
		scope := model.Scope{WorkspaceID: p.WorkspaceID, AppID: appID, UserID: p.KeyID}
		v, err := s.RunAPIChat(ctx, scope, harness.APIRequest{
			Attachments: in.Attachments, RequestID: in.RequestID, Query: in.Query, ConversationID: in.ConversationID,
		}, HarnessStream(stream))
		if err != nil {
			return Answer{}, err
		}
		return HarnessAnswer(v)
	default:
		return Answer{}, apikey.ErrDenied
	}
}

// HarnessAnswer keeps initial and resumed streams on the same public contract.
func HarnessAnswer(v harness.APIResult) (Answer, error) {
	out := Answer{RunID: v.RunID, ConversationID: v.ConversationID, Status: v.Status, Async: v.Async, IncludeSteps: v.IncludeSteps, Steps: v.Steps}
	if v.Status == harness.WaitingApproval {
		out.Approvals = v.Approvals
		return out, nil
	}
	if v.Async {
		return out, nil
	}
	if v.Status != harness.Succeeded || strings.TrimSpace(v.Answer) == "" {
		// Preserve the terminal reason (including a rejected approval or
		// an unconfirmed write) even when the tool sent no error body.
		if (v.Status == harness.Failed || v.Status == harness.NeedsReconciliation) && v.ErrorCode != "" {
			out.ErrorCode, out.APIMCPError = v.ErrorCode, v.APIMCPError
			return out, ErrRun
		}
		return Answer{}, ErrRun
	}
	out.Answer = v.Answer
	return out, nil
}
