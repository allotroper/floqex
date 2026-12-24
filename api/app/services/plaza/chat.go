package plaza

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"gorm.io/gorm"
)

func copyInputsJSON(raw json.RawMessage) *json.RawMessage {
	if len(raw) == 0 {
		def := json.RawMessage("{}")
		return &def
	}
	copied := append(json.RawMessage(nil), raw...)
	return &copied
}

func titleFromQuery(q string) string {
	q = strings.TrimSpace(q)
	if q == "" {
		return "广场对话"
	}
	const maxLen = 255
	r := []rune(q)
	if len(r) > maxLen {
		return string(r[:maxLen])
	}
	return q
}

// PreparePlazaConversationForWorkflow 创建或加载广场会话，并把会话 ID 写入 startInputs（供 FillEmptyStartConversationID 之前使用）。
func PreparePlazaConversationForWorkflow(
	workspaceID, appID, releaseID, userID, clientConversationID, query string,
	inputs json.RawMessage,
	startInputs *base.Inputs,
) (*plaza_chat_conversation.PlazaChatConversation, error) {
	return prepareConversation(database.DB, workspaceID, appID, releaseID, userID, clientConversationID, query, inputs, startInputs, nil)
}

func prepareConversation(db *gorm.DB, workspaceID, appID, releaseID, userID, clientConversationID, query string, inputs json.RawMessage, startInputs *base.Inputs, files attachments.Inputs) (*plaza_chat_conversation.PlazaChatConversation, error) {
	uid := strings.TrimSpace(userID)
	var userIDPtr *string
	if uid != "" {
		userIDPtr = &uid
	}

	inputsCopy := copyInputsJSON(inputs)
	cid := strings.TrimSpace(clientConversationID)

	if cid != "" {
		var conv plaza_chat_conversation.PlazaChatConversation
		err := db.Where("id = ? AND workspace_id = ? AND app_id = ?", cid, workspaceID, appID).First(&conv).Error
		if err != nil || conv.ID == "" {
			return nil, ErrConversationNotFound
		}
		if conv.UserId != nil && strings.TrimSpace(*conv.UserId) != "" {
			if uid == "" || *conv.UserId != uid {
				return nil, ErrConversationForbidden
			}
		}
		if len(files) > 0 && (conv.UserId == nil || *conv.UserId != uid || conv.Mode != "chat") {
			return nil, ErrConversationForbidden
		}
		conv.Inputs = inputsCopy
		if err := db.Model(&conv).Update("inputs", inputsCopy).Error; err != nil {
			return nil, fmt.Errorf("更新广场会话: %w", err)
		}
		workflow.UpsertInput(startInputs, "conversation_id", conv.ID)
		return &conv, nil
	}

	conv := plaza_chat_conversation.PlazaChatConversation{
		WorkspaceId:  workspaceID,
		UserId:       userIDPtr,
		AppId:        appID,
		AppReleaseId: releaseID,
		Title:        titleFromQuery(query),
		Mode:         "chat",
		Inputs:       inputsCopy,
	}
	if len(files) > 0 && strings.TrimSpace(query) == "" {
		conv.Title = files.Title()
	}
	if err := db.Create(&conv).Error; err != nil {
		return nil, fmt.Errorf("创建广场会话: %w", err)
	}
	workflow.UpsertInput(startInputs, "conversation_id", conv.ID)
	return &conv, nil
}

// PersistPlazaChatTurn 在单次工作流成功后写入用户/助手消息并更新会话 last_message_at。
func PersistPlazaChatTurn(conv *plaza_chat_conversation.PlazaChatConversation, releaseID, query, assistant string, runs ...attachments.Run) error {
	if conv == nil || conv.ID == "" {
		return nil
	}
	now := time.Now()
	return database.DB.Transaction(func(tx *gorm.DB) error {
		userMsg := plaza_chat_message.PlazaChatMessage{
			WorkspaceId:    conv.WorkspaceId,
			AppId:          conv.AppId,
			AppReleaseId:   releaseID,
			ConversationId: conv.ID,
			Role:           plaza_chat_message.RoleUser,
			Content:        query,
			IsFinal:        true,
		}
		if err := tx.Create(&userMsg).Error; err != nil {
			return err
		}
		if len(runs) > 0 && runs[0].ID != "" {
			if err := attachments.LinkMessage(tx, runs[0], userMsg.ID); err != nil {
				return err
			}
		}
		asstMsg := plaza_chat_message.PlazaChatMessage{
			WorkspaceId:    conv.WorkspaceId,
			AppId:          conv.AppId,
			AppReleaseId:   releaseID,
			ConversationId: conv.ID,
			Role:           plaza_chat_message.RoleAssistant,
			Content:        assistant,
			IsFinal:        true,
		}
		if err := tx.Create(&asstMsg).Error; err != nil {
			return err
		}
		return tx.Model(&plaza_chat_conversation.PlazaChatConversation{}).
			Where("id = ?", conv.ID).
			Updates(map[string]interface{}{
				"last_message_at": now,
			}).Error
	})
}

func PersistPlazaAfterWorkflowSuccess(
	graph *workflow.Graph,
	result workflow.RunResult,
	conv *plaza_chat_conversation.PlazaChatConversation,
	releaseID, query string, runs ...attachments.Run,
) error {
	if conv == nil || result.Err != nil {
		return nil
	}
	assistant := workflow.AssistantOutputText(*graph, result)
	return PersistPlazaChatTurn(conv, releaseID, query, assistant, runs...)
}
