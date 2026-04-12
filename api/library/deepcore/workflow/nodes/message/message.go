package message

import (
	"context"
	"fmt"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_conversation"
	"github.com/allotroper/floqex/api/app/models/core_message"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
	"strings"

	"gorm.io/gorm"
)

type Node struct {
	base.Node
}

func Create() (node *Node) {
	node = new(Node)
	node.ID = "5"
	node.Name = "消息"
	node.Description = "写入会话消息"
	node.IconSvg = icons.Message
	node.Slug = constant.NodeObjectSlugMessage
	node.Inputs = &base.Inputs{
		Data: []base.Input{
			{Name: "conversation_id", Type: constant.ParameterTypeString},
			{Name: "role", Type: constant.ParameterTypeString},
			{Name: "content", Type: constant.ParameterTypeString},
		},
	}
	node.Outputs = &base.Outputs{
		Data: []base.Output{
			{Name: "message", Type: constant.ParameterTypeObject},
		},
	}
	return
}

func (node *Node) Convert() base.WorkflowNode {
	node.Node.Convert()
	return node
}

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	events := make(chan base.Event)
	finalCh := make(chan base.FinalResult, 1)
	close(events)

	go func() {
		out := node.Outputs
		if out == nil {
			out = &base.Outputs{}
		}

		conversationID := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "conversation_id"))
		appID := resolveString(node.AppID, nodeutils.GetInputString(node.Inputs, "app_id"))
		userID := node.UserID
		role := strings.ToLower(strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "role")))
		content := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "content"))

		if conversationID == "" {
			finalCh <- failed(node.Inputs, out, "conversation_id is required")
			return
		}
		if role == "" {
			finalCh <- failed(node.Inputs, out, "role is required")
			return
		}
		if content == "" {
			finalCh <- failed(node.Inputs, out, "content is required")
			return
		}
		if !isAllowedRole(role) {
			finalCh <- failed(node.Inputs, out, "role must be one of user/assistant/system/tool")
			return
		}

		resolvedAppID, err := ensureConversation(ctx, conversationID, appID, userID)
		if err != nil {
			finalCh <- failed(node.Inputs, out, err.Error())
			return
		}
		row, err := createMessage(ctx, conversationID, resolvedAppID, userID, role, content)
		if err != nil {
			finalCh <- failed(node.Inputs, out, err.Error())
			return
		}

		setMessageOutput(out, map[string]any{
			"conversation_id": conversationID,
			"app_id":          resolvedAppID,
			"role":            role,
			"content":         content,
			"message_id":      row.ID,
		})
		finalCh <- base.FinalResult{
			Status:  base.RunStatusSuccess,
			Inputs:  node.Inputs,
			Outputs: out,
		}
	}()

	return base.NodeRunResult{
		Events: events,
		Final:  func() base.FinalResult { return <-finalCh },
		Cancel: func() {},
	}
}

func resolveString(primary, fallback string) string {
	if s := strings.TrimSpace(primary); s != "" {
		return s
	}
	return strings.TrimSpace(fallback)
}

func ensureConversation(ctx context.Context, conversationID, appID, userID string) (string, error) {
	var conv core_conversation.CoreConversation
	err := database.DB.WithContext(ctx).
		Where("id = ?", conversationID).
		First(&conv).Error
	if err == nil {
		if strings.TrimSpace(conv.AppId) != "" {
			return conv.AppId, nil
		}
		if strings.TrimSpace(appID) != "" {
			return appID, nil
		}
		return "", fmt.Errorf("conversation app_id is empty")
	}
	if err != gorm.ErrRecordNotFound {
		return "", fmt.Errorf("query conversation failed: %w", err)
	}
	if strings.TrimSpace(appID) == "" {
		return "", fmt.Errorf("app_id is required when creating conversation")
	}

	conv = core_conversation.CoreConversation{
		BaseModel: models.BaseModel{ID: conversationID},
		AppId:     appID,
		UserId:    strPtr(userID),
		Name:      "workflow conversation",
		Mode:      "workflow",
	}
	if err := database.DB.WithContext(ctx).Create(&conv).Error; err != nil {
		return "", fmt.Errorf("create conversation failed: %w", err)
	}
	return appID, nil
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func createMessage(
	ctx context.Context,
	conversationID string,
	appID string,
	userID string,
	role string,
	content string,
) (core_message.CoreMessage, error) {
	row := core_message.CoreMessage{
		ConversationId: conversationID,
		Role:           role,
		Content:        content,
		IsFinal:        role == "assistant",
		AppId:          appID,
		UserId:         strPtr(userID),
	}
	if err := database.DB.WithContext(ctx).Create(&row).Error; err != nil {
		return core_message.CoreMessage{}, fmt.Errorf("create message failed: %v", err)
	}
	return row, nil
}

func isAllowedRole(role string) bool {
	switch role {
	case "user", "assistant", "system", "tool":
		return true
	default:
		return false
	}
}

func setMessageOutput(out *base.Outputs, data map[string]any) {
	if out == nil {
		return
	}
	v := any(data)
	if o := nodeutils.FindOutput(out, "message"); o != nil {
		o.Type = constant.ParameterTypeObject
		o.Value = &v
		return
	}
	out.Data = append(out.Data, base.Output{
		Name:  "message",
		Type:  constant.ParameterTypeObject,
		Value: &v,
	})
}

func failed(inputs *base.Inputs, outputs *base.Outputs, msg string) base.FinalResult {
	return base.FinalResult{
		Status:  base.RunStatusFailed,
		Inputs:  inputs,
		Outputs: outputs,
		Error:   msg,
	}
}
