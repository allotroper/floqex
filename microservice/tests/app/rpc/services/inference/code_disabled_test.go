package inference_test

import (
	"context"
	"strings"
	"testing"
	"time"

	pb "github.com/allotroper/floqex/microservice/app/rpc/pb/server/inference"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCodeExecuteWorkerDisabled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	client := inferenceClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for _, lang := range []string{"", "python", "py", "javascript"} {
		resp, err := client.CodeExecuteWorker(ctx, &pb.CodeExecuteWorkerRequest{
			Language: lang, Code: "def main(args): return args", ArgsJson: `{"runner":"local"}`,
		})
		if resp != nil || status.Code(err) != codes.FailedPrecondition || !strings.Contains(status.Convert(err).Message(), "共享代码执行已停用") {
			t.Fatalf("legacy code execution must be disabled for %q, got %v", lang, err)
		}
	}
}
