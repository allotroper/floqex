package llm

import (
	"context"
	"errors"
	"strings"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/filetools"
	model "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
)

// A file-enabled LLM may answer without opening any file. Only the final
// answer is a workflow output. Intermediate turns are private to this node.
func (node *Node) generateWithFiles(ctx context.Context, events chan<- base.Event, system, user string, images []*pb.ImageInput, params ModelParams) (string, error) {
	if !node.AcceptsFiles() || !node.Files.Current || node.Files.History {
		return "", errors.New("当前节点没有本轮文件读取权限")
	}
	var history []model.Turn
	calls := 0
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		req := model.Request{WorkspaceID: node.WorkspaceID, ProviderID: node.ProviderConfig.ProviderID, ModelID: node.ProviderConfig.ModelID, ModelParams: params, System: system, Query: user, Images: images, History: history}
		if err := filetools.Prepare(ctx, node.Files, &req); err != nil {
			return "", err
		}
		turn, err := model.Generate(ctx, node.Files.DB, req)
		if err != nil {
			return "", err
		}
		if len(turn.Calls) == 0 {
			if strings.TrimSpace(turn.Text) == "" {
				return "", model.ErrInvalid
			}
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case events <- base.Event{OutputName: "answer", Append: turn.Text}:
				return turn.Text, nil
			}
		}
		calls += len(turn.Calls)
		if calls > 16 || len(turn.Calls) > filetools.MaxCallsPerTurn {
			return "", errors.New("超过文件工具调用上限，请缩小读取范围")
		}
		for _, c := range turn.Calls {
			if !filetools.Valid(c) {
				return "", errors.New("文件工具参数无效")
			}
			turn.Results = append(turn.Results, filetools.Pending)
		}
		history = append(history, turn)
	}
}
