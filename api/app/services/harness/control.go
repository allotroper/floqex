package harness

import (
	"context"
	"encoding/json"
	"errors"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Command struct {
	CommandID        string `json:"command_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Action           string `json:"action"`
}
type StepView struct {
	Workflow *WorkflowView `json:"workflow,omitempty"`
	*ToolView
	SkillName    string   `json:"skill_name,omitempty"`
	DraftID      string   `json:"draft_id,omitempty"`
	LoadedSkills []string `json:"loaded_skills,omitempty"`
	Position     int      `json:"position"`
	Kind         string   `json:"kind"`
	Status       string   `json:"status"`
	TaskID       string   `json:"task_id"`
	ParentID     string   `json:"parent_id"`
	RoleID       string   `json:"role_id"`
	RoleName     string   `json:"role_name"`
	Assignment   string   `json:"assignment,omitempty"`
	Text         string   `json:"text,omitempty"`
	Thinking     string   `json:"thinking,omitempty"`
}
type RunView struct {
	PreviewsHidden bool       `json:"previews_hidden,omitempty"`
	WorkflowReason string     `json:"workflow_reason,omitempty"`
	Origin         string     `json:"origin"`
	RunID          string     `json:"run_id"`
	ConversationID string     `json:"conversation_id"`
	VersionID      string     `json:"version_id"`
	Status         string     `json:"status"`
	Revision       int64      `json:"revision"`
	LastSeq        int64      `json:"last_seq"`
	Query          string     `json:"query"`
	Answer         string     `json:"answer"`
	ErrorCode      string     `json:"error_code"`
	Steps          []StepView `json:"steps"`
}

func agentRun(tx *gorm.DB, scope model.Scope, id, strength string) (model.Run, error) {
	if !validID(id) || !validID(scope.WorkspaceID) || !validID(scope.AppID) || !validID(scope.UserID) {
		return model.Run{}, ErrDenied
	}
	var r model.Run
	err := tx.Clauses(clause.Locking{Strength: strength}).Where("id=? AND workspace_id=? AND app_id=? AND user_id=? AND origin IN ?", id, scope.WorkspaceID, scope.AppID, scope.UserID, []string{model.OriginDebug, model.OriginPlaza}).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Run{}, ErrDenied
	}
	if err != nil {
		return model.Run{}, err
	}
	return r, authorizeRun(tx, r)
}

// Only explicit public fields are projected. Never serialize internal task
// queries (which may contain conversation history), prompts or raw receipts.
func (s *Service) Snapshot(ctx context.Context, scope model.Scope, id string) (RunView, error) {
	var v RunView
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := agentRun(tx, scope, id, "SHARE")
		if err != nil {
			return err
		}
		session, state, err := loadState(tx, id)
		if err != nil && !(r.Status == Failed && errors.Is(err, ErrCheckpoint)) {
			return err
		}
		v = RunView{Origin: r.Origin, Steps: []StepView{}, RunID: id, Status: r.Status, Revision: r.Revision, LastSeq: r.Revision, VersionID: session.VersionID, Query: session.Query, Answer: session.Answer, ErrorCode: r.ErrorCode}
		if session.ConversationID != nil {
			v.ConversationID = *session.ConversationID
		}
		if state == nil {
			return nil
		}
		v.PreviewsHidden = state.privateTurns()
		var steps []model.Step
		if err = tx.Where("run_id=?", id).Order("position").Find(&steps).Error; err != nil {
			return err
		}
		tools, err := stepTools(tx, r, steps)
		if err != nil {
			return err
		}
		workflows, err := state.workflowViews(tx, r, steps)
		if err != nil {
			return err
		}
		if state.Flows != nil && r.ErrorCode == "workflow_rejected" {
			v.WorkflowReason = state.Flows.Reason
		}
		for _, step := range steps {
			var input stepInput
			if json.Unmarshal([]byte(step.Input), &input) != nil {
				return ErrCheckpoint
			}
			task := state.Tasks[input.Task]
			if task == nil {
				return ErrCheckpoint
			}
			role, ok := state.role(task.RoleID)
			if !ok {
				return ErrCheckpoint
			}
			if v.PreviewsHidden {
				step.Assignment, step.PublicText, step.PublicThinking = "", "", ""
			}
			v.Steps = append(v.Steps, StepView{Workflow: workflows[step.ID], ToolView: tools[step.ID], SkillName: input.SkillName, DraftID: input.DraftID, LoadedSkills: input.LoadedSkills, Position: step.Position, Kind: step.Kind, Status: step.Status,
				TaskID: input.Task, ParentID: task.Parent, RoleID: role.ID, RoleName: role.Name,
				Assignment: step.Assignment, Text: step.PublicText, Thinking: step.PublicThinking})
		}
		return nil
	})
	if err != nil {
		return RunView{}, err
	}
	return v, nil
}

func (s *Service) Control(ctx context.Context, scope model.Scope, id string, c Command) (RunView, error) {
	if !validKey(c.CommandID) || c.ExpectedRevision < 1 {
		return RunView{}, ErrInvalid
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := agentRun(tx, scope, id, "UPDATE")
		if err != nil {
			return err
		}
		var prior model.Command
		err = tx.Where("run_id=? AND command_id=?", id, c.CommandID).Take(&prior).Error
		if err == nil {
			if prior.ExpectedRevision != c.ExpectedRevision || prior.Action != c.Action {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if r.Revision != c.ExpectedRevision {
			return ErrConflict
		}
		var next string
		switch c.Action {
		case "pause":
			if r.Status != Running && r.Status != Queued && r.Status != WaitingApproval {
				return ErrConflict
			}
			next = Paused
		case "resume":
			if r.Status != Paused {
				return ErrConflict
			}
			next = Queued
		case "cancel":
			if r.Status != Running && r.Status != Queued && r.Status != WaitingApproval && r.Status != Paused {
				return ErrConflict
			}
			next = Canceled
		default:
			return ErrInvalid
		}
		var step model.Step
		if err = tx.Where("run_id=? AND status IN ?", id, []string{Running, Queued, WaitingApproval}).Order("position").Take(&step).Error; err != nil {
			return err
		}
		if next == Queued {
			next, err = activeStatus(tx, id)
			if err != nil {
				return err
			}
		} else {
			uncertain, err := interruptSteps(tx, id, next)
			if err != nil {
				return err
			}
			if uncertain {
				next = NeedsReconciliation
				r.ErrorCode = "write_unconfirmed"
			}
		}
		if err = tx.Create(&model.Command{RunID: id, CommandID: c.CommandID, ExpectedRevision: c.ExpectedRevision, Action: c.Action}).Error; err != nil {
			return err
		}
		return advance(tx, &r, step.ID, next, "run."+c.Action)
	})
	if err != nil {
		return RunView{}, err
	}
	return s.Snapshot(ctx, scope, id)
}

// FindSubmission resolves the caller's own request key after a lost POST response.
func (s *Service) FindSubmission(ctx context.Context, scope model.Scope, key string) (RunView, error) {
	if !validKey(key) || !validID(scope.WorkspaceID) || !validID(scope.AppID) || !validID(scope.UserID) {
		return RunView{}, ErrDenied
	}
	var row model.Run
	err := s.db.WithContext(ctx).Select("id").Where("workspace_id=? AND app_id=? AND user_id=? AND request_id=?", scope.WorkspaceID, scope.AppID, scope.UserID, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return RunView{}, ErrDenied
	}
	if err != nil {
		return RunView{}, err
	}
	return s.Snapshot(ctx, scope, row.ID)
}
