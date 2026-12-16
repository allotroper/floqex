package memory

import (
	"errors"
	"strings"
)

const (
	ScopeMemory          = "memory"
	UserScopePrefix      = "user:"
	LegacyScopeLongTerm  = "long_term"
	LegacyScopeShortTerm = "short_term"
)

// UserScope 使用服务端运行用户隔离会话记忆，保留原始会话 ID 供查询。
func UserScope(userID string) string {
	return UserScopePrefix + userID
}

func ConversationScope(userScoped bool, userID string) (string, error) {
	if !userScoped {
		return ScopeMemory, nil
	}
	if strings.TrimSpace(userID) == "" {
		return "", errors.New("会话记忆缺少运行用户")
	}
	return UserScope(userID), nil
}

const (
	SourceTypeUser         = "user"
	SourceTypeConversation = "conversation"
)

const (
	MemoryTypeShortTerm = "short_term"
	MemoryTypeLongTerm  = "long_term"
)

const (
	SegmentTypeShortLean       = "short_lean"
	SegmentTypeShortStructured = "short_structured"
	SegmentTypeLongFact        = "long_fact"
)
