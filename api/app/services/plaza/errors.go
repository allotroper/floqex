package plaza

import "errors"

var (
	// ErrReleaseNotFound 工作空间下该应用尚无发布记录。
	ErrReleaseNotFound = errors.New("应用尚未发布")
	// ErrConversationNotFound 广场会话不存在（客户端传入的 conversation_id 无效）。
	ErrConversationNotFound = errors.New("会话不存在")
	// ErrConversationForbidden 当前用户无权使用该广场会话。
	ErrConversationForbidden = errors.New("无权访问该会话")
)
