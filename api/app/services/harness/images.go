package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/harness"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/attachments"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"gorm.io/gorm"
)

const (
	viewImage       = "view_image"
	listImages      = "list_conversation_images"
	historyPageSize = 8
)

var (
	errDocumentRead = errors.New("harness: document unavailable")
	errImageRead    = errors.New("harness: image unavailable")
	errImageModel   = errors.New("harness: model did not process images")
)

func agentImages(r model.Run, session *model.AgentSession) attachments.Run {
	run := attachments.Run{Scope: attachments.Scope{WorkspaceID: r.WorkspaceID, AppID: r.AppID, ActorID: r.UserID, Origin: r.Origin}, ID: r.ID, Kind: "agent"}
	if session != nil {
		run.VersionID = session.VersionID
		if session.ConversationID != nil {
			run.ConversationID = *session.ConversationID
		}
	}
	return run
}

// Direct actions execute only their pre-processing and selected workflow.
func (a *agentState) acceptsAttachment(public bool, forwards func(cfg.WorkflowBinding) bool) bool {
	if a.Flows != nil && a.Flows.Manual != nil {
		if a.Flows.Manual.Mode == "direct" {
			for _, stage := range a.stages(a.Tasks["root"], false) {
				if forwards(stage.binding) {
					return true
				}
			}
			return false
		}
		if len(a.Config.Workflows.Manual) > 0 && forwards(a.Config.Workflows.Manual[0]) {
			return true
		}
	}
	return public
}

// Older workers must not silently drop the attachments of a resumed task.
func (a *agentState) attachmentSchema(schema int) int {
	switch {
	case schema == 0:
		return 0
	case len(a.CurrentDocuments) > 0:
		return 5
	case len(a.CurrentImages) > 0 || len(a.RecentImages) > 0:
		return 4
	default:
		return schema
	}
}

func (a *agentState) bindAttachments(tx *gorm.DB, r model.Run, session model.AgentSession, inputs attachments.Inputs) error {
	run := agentImages(r, &session)
	if len(inputs) > 0 {
		if inputs.HasImages() && !a.acceptsAttachment(a.Config.AcceptsImages(), func(b cfg.WorkflowBinding) bool { return b.ForwardImages }) {
			return fmt.Errorf("%w，当前任务没有配置接收本轮图片的角色或工作流", cfg.ErrImageConfig)
		}
		if inputs.HasDocuments() && !a.acceptsAttachment(a.Config.AcceptsDocuments(), func(b cfg.WorkflowBinding) bool { return b.ForwardDocuments }) {
			return fmt.Errorf("%w，当前任务没有配置接收本轮文档的角色或工作流", cfg.ErrInvalid)
		}
		if err := attachments.Bind(tx, run, inputs); err != nil {
			return err
		}
		for _, input := range inputs {
			if input.Type == "document" {
				a.CurrentDocuments = append(a.CurrentDocuments, input.FileID)
			} else {
				a.CurrentImages = append(a.CurrentImages, input.FileID)
			}
		}
	}
	if r.Origin == model.OriginPlaza {
		if err := chatMessage(tx, r, session, msg.RoleUser, session.Query, len(inputs) > 0); err != nil {
			return err
		}
	}
	if run.ConversationID != "" && (a.Config.RootRole.AllowImageHistory || slices.ContainsFunc(a.Config.Roles, func(r cfg.Role) bool { return r.AllowImageHistory })) && attachments.Enabled(tx, r.WorkspaceID) {
		rows, err := attachments.History(tx, run, "", historyPageSize)
		if err != nil {
			return err
		}
		a.RecentImages = rows
	}
	a.Schema = a.attachmentSchema(a.Schema)
	return nil
}

func (a *agentState) loadDocuments(ctx context.Context, db *gorm.DB, r model.Run, session model.AgentSession, id string, role cfg.Role, req *llm.Request) error {
	if len(a.CurrentDocuments) == 0 {
		return nil
	}
	if !role.ReceiveDocuments {
		if id == "root" {
			note := fmt.Sprintf("本轮用户提交了 %d 份文档。当前角色没有收到正文，可使用已配置的角色或工作流处理文档。", len(a.CurrentDocuments))
			routeNote(req, note)
		}
		return nil
	}
	run := agentImages(r, &session)
	run.RoleID = role.ID
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return attachments.GrantDocuments(tx, run, id)
	}); err != nil {
		return errDocumentRead
	}
	docs, err := attachments.Documents(ctx, db, run, id)
	if err != nil {
		return errDocumentRead
	}
	// Only modify the transient user message, never the checkpoint or system prompt.
	if req.Query != "" {
		req.Query += "\n\n"
	}
	req.Query += docs
	return nil
}

func routeNote(req *llm.Request, note string) {
	if strings.TrimSpace(req.Query) == "" {
		req.Query = note
	} else {
		req.System += "\n" + note
	}
}

func (a *agentState) offerImages(id string, role cfg.Role, req *llm.Request) {
	if id == "root" && len(a.CurrentImages) > 0 && !role.ReceiveImages {
		// Routing information for a text supervisor, never a fabricated question.
		note := fmt.Sprintf("本轮用户提交了 %d 张图片。当前角色没有收到原图，可使用已配置的视觉角色或工作流获取结果。", len(a.CurrentImages))
		routeNote(req, note)
	}
	if !role.AllowImageHistory || len(a.RecentImages) == 0 {
		return
	}
	b, _ := json.Marshal(a.RecentImages)
	req.System += "\n会话历史图片索引（turn 为轮次，ordinal 为该轮图片序号，expired 为是否过期）。仅在需要核实原图时调用 view_image。已过期请用户重新上传。索引及工具标识仅供内部查询，不要输出给用户。\n" + string(b)
	req.Tools = append(req.Tools, llm.Tool{Name: viewImage, Description: "按当前会话索引的 id 查看一张历史图片，原图随下一次推理提供。", Schema: json.RawMessage(`{"type":"object","properties":{"image_id":{"type":"string"}},"required":["image_id"],"additionalProperties":false}`)})
	if len(a.RecentImages) == historyPageSize {
		req.Tools = append(req.Tools, llm.Tool{Name: listImages, Description: "以当前页最后一项的 id 为 before，查询更早的历史图片索引。", Schema: json.RawMessage(`{"type":"object","properties":{"before":{"type":"string"}},"required":["before"],"additionalProperties":false}`)})
	}
}

func (a *agentState) loadImages(ctx context.Context, db *gorm.DB, r model.Run, session model.AgentSession, id string, role cfg.Role, req *llm.Request) error {
	current := role.ReceiveImages && len(a.CurrentImages) > 0
	task := a.Tasks[id]
	if len(task.SelectedImages) > 0 && !role.AllowImageHistory {
		return ErrDenied
	}
	if !current && len(task.SelectedImages) == 0 && (!role.AllowImageHistory || len(a.RecentImages) == 0) {
		return nil
	}
	if err := role.ValidateVision(db.WithContext(ctx), r.WorkspaceID, role.ProviderID, role.ModelID); err != nil {
		return errImageModel
	}
	if !current && len(task.SelectedImages) == 0 {
		return nil
	}
	run := agentImages(r, &session)
	run.RoleID = role.ID
	if current {
		if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return attachments.Grant(tx, run, id) }); err != nil {
			return errImageRead
		}
	}
	images, err := attachments.Images(ctx, db, run, id, current)
	want := len(task.SelectedImages)
	if current {
		want += len(a.CurrentImages)
	}
	if err != nil || len(images) != want {
		return errImageRead
	}
	req.Images = images
	return nil
}

type imageArgs struct {
	ImageID string `json:"image_id"`
	Before  string `json:"before"`
}

func validImageCall(c llm.Call) bool {
	var args imageArgs
	if decode(c.Arguments, &args) != nil {
		return false
	}
	if c.Name == viewImage {
		return validKey(args.ImageID) && args.Before == ""
	}
	return c.Name == listImages && validKey(args.Before) && args.ImageID == ""
}

// Only opaque handles actually offered to this task can be used. Pagination
// grants access to metadata only, and never to a different role's selection.
func (a *agentState) imageCall(tx *gorm.DB, r model.Run, id string, c llm.Call) (string, error) {
	task := a.Tasks[id]
	role, ok := a.role(task.RoleID)
	if !ok || !role.AllowImageHistory || !validImageCall(c) || len(a.RecentImages) == 0 {
		return "", errAction
	}
	if err := role.ValidateVision(tx, r.WorkspaceID, role.ProviderID, role.ModelID); err != nil {
		return "", ErrDenied
	}
	var session model.AgentSession
	if err := tx.Select("conversation_id", "version_id").Where("run_id=?", r.ID).Take(&session).Error; err != nil {
		return "", err
	}
	run := agentImages(r, &session)
	run.RoleID = role.ID
	var args imageArgs
	if err := decode(c.Arguments, &args); err != nil {
		return "", errAction
	}
	if c.Name == listImages {
		last := a.RecentImages
		if len(task.OlderImages) > 0 {
			last = task.OlderImages
		}
		if len(a.RecentImages) != historyPageSize || last[len(last)-1].ID != args.Before {
			return "请使用已返回索引中最后一项的 id。", nil
		}
		older, err := attachments.History(tx, run, args.Before, historyPageSize)
		if err != nil {
			return "历史图片索引不可用。", nil
		}
		if len(older) == 0 {
			return "没有更早的图片。", nil
		}
		task.OlderImages = append(task.OlderImages, older...)
		data, _ := json.Marshal(older)
		return string(data), nil
	}
	found := func(row attachments.HistoryImage) bool { return row.ID == args.ImageID }
	if !slices.ContainsFunc(a.RecentImages, found) && !slices.ContainsFunc(task.OlderImages, found) {
		return "无法访问该图片，请核对本会话的图片索引。", nil
	}
	if !slices.Contains(task.SelectedImages, args.ImageID) {
		err := attachments.SelectHistory(tx, run, id, []string{args.ImageID}, role.ReceiveImages)
		if errors.Is(err, attachments.ErrTooLarge) {
			return attachments.ErrTooLarge.Error(), nil
		}
		if errors.Is(err, attachments.ErrExpired) || errors.Is(err, attachments.ErrDenied) || errors.Is(err, attachments.ErrInvalid) {
			return "图片不可用或已过期，请用户重新上传。", nil
		}
		if err != nil {
			return "", err
		}
		task.SelectedImages = append(task.SelectedImages, args.ImageID)
	}
	return "已选择历史图片，请根据本次提供的原图回答。", nil
}
