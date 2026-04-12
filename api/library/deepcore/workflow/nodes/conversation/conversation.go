package conversation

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
	"strconv"
	"strings"

	"gorm.io/gorm"
)

type Node struct {
	base.Node
}

func Create() (node *Node) {
	node = new(Node)
	node.ID = "4"
	node.Name = "会话"
	node.Description = "读取会话历史消息"
	node.IconSvg = icons.Conversation
	node.Slug = constant.NodeObjectSlugConversation
	node.Inputs = &base.Inputs{
		Data: []base.Input{
			{Name: "conversation_id", Type: constant.ParameterTypeString},
			{Name: "rounds", Type: constant.ParameterTypeInt},
		},
	}
	node.Outputs = &base.Outputs{
		Data: []base.Output{
			{Name: "message_list", Type: constant.ParameterTypeArray},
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
		if conversationID == "" {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   "conversation_id is required",
			}
			return
		}

		roundsValue, _ := nodeutils.GetInputValue(node.Inputs, "rounds")
		rounds, ok := parsePositiveInt(roundsValue)
		if !ok {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   "rounds is required and must be greater than 0",
			}
			return
		}
		appID := strings.TrimSpace(node.AppID)
		if appID == "" {
			appID = strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "app_id"))
		}
		userID := strings.TrimSpace(node.UserID)

		if err := ensureConversation(ctx, conversationID, appID, userID); err != nil {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   err.Error(),
			}
			return
		}

		messages, err := loadLatestMessages(ctx, conversationID, rounds)
		if err != nil {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   err.Error(),
			}
			return
		}

		setMessageListOutput(out, messages)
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

func parsePositiveInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, t > 0
	case int32:
		n := int(t)
		return n, n > 0
	case int64:
		n := int(t)
		return n, n > 0
	case float64:
		n := int(t)
		return n, float64(n) == t && n > 0
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(t))
		if err != nil {
			return 0, false
		}
		return parsed, parsed > 0
	default:
		return 0, false
	}
}

func ensureConversation(ctx context.Context, conversationID, appID, userID string) error {
	var conv core_conversation.CoreConversation
	err := database.DB.WithContext(ctx).
		Where("id = ?", conversationID).
		First(&conv).Error
	if err == nil {
		return nil
	}
	if err != gorm.ErrRecordNotFound {
		return fmt.Errorf("query conversation failed: %w", err)
	}
	if strings.TrimSpace(appID) == "" {
		return fmt.Errorf("app_id is required when creating conversation")
	}

	conv = core_conversation.CoreConversation{
		BaseModel: models.BaseModel{ID: conversationID},
		AppId:     appID,
		UserId:    strPtr(userID),
		Name:      "workflow conversation",
		Mode:      "workflow",
	}
	if err := database.DB.WithContext(ctx).Create(&conv).Error; err != nil {
		return fmt.Errorf("create conversation failed: %w", err)
	}
	return nil
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func loadLatestMessages(ctx context.Context, conversationID string, rounds int) ([]map[string]string, error) {
	var rows []core_message.CoreMessage

	if err := database.DB.WithContext(ctx).
		Where("conversation_id = ?", conversationID).
		Order("created_at DESC").
		Limit(rounds).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load message history failed: %w", err)
	}

	for left, right := 0, len(rows)-1; left < right; left, right = left+1, right-1 {
		rows[left], rows[right] = rows[right], rows[left]
	}

	messageList := make([]map[string]string, 0, len(rows)*2)
	for i := range rows {
		role := strings.TrimSpace(rows[i].Role)
		content := strings.TrimSpace(rows[i].Content)
		if role != "" && content != "" {
			messageList = append(messageList, map[string]string{
				"role":    role,
				"content": content,
			})
		}
	}
	return messageList, nil
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

func formatMessageListForLog(msgs []map[string]string) string {
	var sb strings.Builder
	for _, m := range msgs {
		sb.WriteString(m["role"])
		sb.WriteString(": ")
		sb.WriteString(m["content"])
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String())
}

func setMessageListOutput(out *base.Outputs, messageList []map[string]string) {
	if out == nil {
		return
	}
	v := any(messageList)
	if o := nodeutils.FindOutput(out, "message_list"); o != nil {
		o.Type = constant.ParameterTypeArray
		o.Value = &v
		return
	}
	out.Data = append(out.Data, base.Output{
		Name:  "message_list",
		Type:  constant.ParameterTypeArray,
		Value: &v,
	})
}
