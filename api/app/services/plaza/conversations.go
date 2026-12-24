package plaza

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"gorm.io/gorm"
)

const maxPlazaConvPerPage = 50

const (
	defaultPlazaMessagePage = 30
	maxPlazaMessagePageSize = 100
)

// GetPlazaConversationMessages 校验权限后返回会话及一页消息（时间正序）。
// beforeMessageID 为空时取最新一页；否则取 id 小于 beforeMessageID 的更早一页。
// hasMore 表示在返回的最早一条之前是否还有更早的消息。
func GetPlazaConversationMessages(workspaceID, appID, conversationID, userID, beforeMessageID string, perPage int) (plaza_chat_conversation.PlazaChatConversation, []plaza_chat_message.PlazaChatMessage, bool, error) {
	var conv plaza_chat_conversation.PlazaChatConversation
	err := database.DB.Where("id = ? AND workspace_id = ? AND app_id = ?", conversationID, workspaceID, appID).First(&conv).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return plaza_chat_conversation.PlazaChatConversation{}, nil, false, ErrConversationNotFound
		}
		return plaza_chat_conversation.PlazaChatConversation{}, nil, false, err
	}
	if conv.ID == "" {
		return plaza_chat_conversation.PlazaChatConversation{}, nil, false, ErrConversationNotFound
	}
	uid := strings.TrimSpace(userID)
	if conv.UserId != nil && strings.TrimSpace(*conv.UserId) != "" {
		if uid == "" || *conv.UserId != uid {
			return plaza_chat_conversation.PlazaChatConversation{}, nil, false, ErrConversationForbidden
		}
	}

	if perPage <= 0 {
		perPage = defaultPlazaMessagePage
	}
	if perPage > maxPlazaMessagePageSize {
		perPage = maxPlazaMessagePageSize
	}
	beforeMessageID = strings.TrimSpace(beforeMessageID)

	q := database.DB.Model(&plaza_chat_message.PlazaChatMessage{}).
		Where("conversation_id = ? AND workspace_id = ? AND app_id = ?", conv.ID, workspaceID, appID)
	if beforeMessageID != "" {
		q = q.Where("id < ?", beforeMessageID)
	}

	var rows []plaza_chat_message.PlazaChatMessage
	err = q.Order("id DESC").Limit(perPage + 1).Find(&rows).Error
	if err != nil {
		return plaza_chat_conversation.PlazaChatConversation{}, nil, false, err
	}

	hasMore := len(rows) > perPage
	if hasMore {
		rows = rows[:perPage]
	}
	if uid != "" && conv.UserId != nil && *conv.UserId == uid {
		var ids []string
		for _, row := range rows {
			if row.Role == plaza_chat_message.RoleUser {
				ids = append(ids, row.ID)
			}
		}
		if len(ids) > 0 {
			views, e := attachments.ForMessages(database.DB, attachments.Scope{WorkspaceID: workspaceID, AppID: appID, ActorID: uid, Origin: "plaza"}, ids)
			if e != nil {
				return conv, nil, false, e
			}
			for i := range rows {
				if v := views[rows[i].ID]; len(v) > 0 {
					rows[i].Attachments, _ = json.Marshal(v)
				}
			}
		}
	}
	if conv.Mode == core_app.AppModeHarness && uid != "" {
		if err := loadMessageStepVisibility(conv, uid, rows); err != nil {
			return plaza_chat_conversation.PlazaChatConversation{}, nil, false, err
		}
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}

	return conv, rows, hasMore, nil
}

// 只取当前页各次运行提交时的开关，旧快照没有该字段时保留 nil。
func loadMessageStepVisibility(conv plaza_chat_conversation.PlazaChatConversation, uid string, rows []plaza_chat_message.PlazaChatMessage) error {
	byRun := make(map[string][]int)
	for i, row := range rows {
		if row.RunID != nil && *row.RunID != "" {
			byRun[*row.RunID] = append(byRun[*row.RunID], i)
		}
	}
	if len(byRun) == 0 {
		return nil
	}

	field := "CASE WHEN JSON_VALID(s.state) THEN JSON_EXTRACT(s.state, '$.Config.include_steps') END"
	if database.DB.Dialector.Name() == "postgres" {
		field = "NULLIF(s.state, '')::json -> 'Config' ->> 'include_steps'"
	}
	var flags []struct {
		RunID        string
		IncludeSteps *bool
	}
	err := database.DB.Table("harness_sessions AS s").
		Select("s.run_id, "+field+" AS include_steps").
		Joins("JOIN harness_runs AS r ON r.id = s.run_id").
		Where("s.conversation_id = ? AND s.run_id IN ?", conv.ID, slices.Sorted(maps.Keys(byRun))).
		Where("r.workspace_id = ? AND r.app_id = ? AND r.user_id = ? AND r.origin = ?", conv.WorkspaceId, conv.AppId, uid, harness.OriginPlaza).
		Find(&flags).Error
	if err != nil {
		return err
	}
	for _, flag := range flags {
		for _, i := range byRun[flag.RunID] {
			rows[i].IncludeSteps = flag.IncludeSteps
		}
	}
	return nil
}

func ListPlazaConversations(c *gin.Context, workspaceID, appID, userID string) ([]plaza_chat_conversation.PlazaChatConversation, paginator.Paging, error) {
	page := cast.ToInt(c.Query(config.Get("paging.url_query_page")))
	if page <= 0 {
		page = 1
	}
	perPage := cast.ToInt(c.Query(config.Get("paging.url_query_per_page")))
	if perPage <= 0 {
		perPage = config.GetInt("paging.per_page")
	}
	if perPage > maxPlazaConvPerPage {
		perPage = maxPlazaConvPerPage
	}

	emptyPager := paginator.Paging{
		CurrentPage: page,
		PerPage:     perPage,
		TotalPage:   1,
		TotalCount:  0,
	}
	if userID == "" {
		return []plaza_chat_conversation.PlazaChatConversation{}, emptyPager, nil
	}

	convWhere := func(db *gorm.DB) *gorm.DB {
		return db.Where("workspace_id = ? AND app_id = ? AND user_id = ?", workspaceID, appID, userID)
	}

	var total int64
	if err := database.DB.Model(&plaza_chat_conversation.PlazaChatConversation{}).
		Scopes(convWhere).
		Count(&total).Error; err != nil {
		return nil, paginator.Paging{}, err
	}

	totalPage := int(math.Ceil(float64(total) / float64(perPage)))
	if totalPage < 1 {
		totalPage = 1
	}
	if page > totalPage {
		page = totalPage
	}
	offset := (page - 1) * perPage

	var rows []plaza_chat_conversation.PlazaChatConversation
	if err := database.DB.Model(&plaza_chat_conversation.PlazaChatConversation{}).
		Scopes(convWhere).
		Order("COALESCE(last_message_at, created_at) DESC").
		Order("id DESC").
		Limit(perPage).
		Offset(offset).
		Find(&rows).Error; err != nil {
		return nil, paginator.Paging{}, err
	}

	return rows, paginator.Paging{
		CurrentPage: page,
		PerPage:     perPage,
		TotalPage:   totalPage,
		TotalCount:  total,
	}, nil
}
