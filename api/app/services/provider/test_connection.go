package provider

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestConnection makes one explicit, bounded inference using stored credentials.
// Only elapsed time or a fixed diagnostic is safe to return to the browser.
func TestConnection(ctx context.Context, workspaceID, providerID, modelID string) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := NewChatRequest(ctx, workspaceID, providerID, modelID, base.ChatParams{MaxTokens: 512})
	if err != nil {
		if ctx.Err() != nil {
			return 0, connectionError(ctx.Err())
		}
		return 0, errors.New("无法测试此模型，请确认供应和语言模型已启用且配置有效")
	}
	req.UserPrompt = "Reply with OK."
	started := time.Now()
	reply, err := GenerateChat(ctx, req)
	if err != nil {
		return 0, connectionError(err)
	}
	if strings.TrimSpace(reply.GetAnswer()) == "" {
		return 0, errors.New("模型未返回有效文本")
	}
	return time.Since(started), nil
}

func connectionError(err error) error {
	code := status.Code(err)
	if code == codes.Unknown {
		code = status.FromContextError(err).Code()
	}
	switch code {
	case codes.DeadlineExceeded:
		return errors.New("连接测试超时，请稍后重试")
	case codes.Canceled:
		return errors.New("连接测试已取消")
	case codes.PermissionDenied, codes.Unauthenticated:
		return errors.New("供应商拒绝访问，请检查 API 密钥及模型权限（401/403）")
	case codes.NotFound:
		return errors.New("供应商未找到接口或模型，请检查基础地址和模型名称（404）")
	case codes.ResourceExhausted:
		return errors.New("请求受限，请检查配额或稍后重试（429）")
	case codes.InvalidArgument:
		return errors.New("供应商拒绝请求参数，请检查协议及模型名称")
	case codes.Unavailable:
		return errors.New("无法连接推理服务或模型供应商，请检查基础地址和服务状态")
	default:
		return errors.New("测试失败，请检查供应协议、基础地址和模型配置")
	}
}
