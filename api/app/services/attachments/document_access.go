package attachments

import (
	"errors"
	"fmt"
)

var (
	errDocumentBudget = errors.New("文档提取的正文超出解析限制，请拆分文件后重试")
	errDocumentOrigin = errors.New("旧版文档引用仅限原广场会话，请上传文件后使用 file 类型")
)

func (in Inputs) Title() string {
	if in.HasFiles() {
		return fmt.Sprintf("文件对话（%d 个）", len(in))
	}
	return fmt.Sprintf("图片对话（%d 张）", len(in))
}
