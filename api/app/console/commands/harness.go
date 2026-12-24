package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/models/toolruntime"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/allotroper/floqex/api/app/services/harness/files"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox/remote"
	"github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/library/storage/minio"
)

// ConfigureSandbox enables only a mutually authenticated, remote execution
// service. Empty configuration leaves all script entry points disabled.
func ConfigureSandbox() error {
	endpoint := config.GetString("HARNESS_SANDBOX_ENDPOINT")
	if endpoint == "" {
		return nil
	}
	r, err := remote.NewClient(endpoint, config.GetString("HARNESS_SANDBOX_CA"), config.GetString("HARNESS_SANDBOX_CERT"), config.GetString("HARNESS_SANDBOX_KEY"))
	if err != nil {
		return sandbox.ErrUnavailable
	}
	return sandbox.Configure(r)
}

var HarnessWorker = &cobra.Command{
	Use: "harness-worker", Short: "Process durable private runs", Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := ConfigureSandbox(); err != nil {
			return err
		}
		grpc.SetupGrpcClient()
		defer grpc.Connection.Close()
		minio.InitMinio()
		storage, err := files.NewMinIO(database.DB)
		if err != nil {
			return err
		}
		service, err := harness.NewRuntime(database.DB, storage)
		if err != nil {
			return err
		}
		w := harness.Worker{Service: service, Owner: uuid.NewString(), Lease: 30 * time.Second, Poll: time.Second,
			OnError: func(code string) { slog.Warn("harness step interrupted", "code", code) }}
		if !database.DB.Migrator().HasTable(&apikey.WorkflowRun{}) {
			return errors.New("API workflow queue missing, run migrate up first")
		}
		// All worker loops must stop before releasing the gRPC connection.
		var workflows sync.WaitGroup
		workflows.Go(func() { external.ServeWorkflows(ctx, database.DB) })
		workflows.Go(func() { attachments.ServeCleanup(ctx, database.DB) })
		defer func() { stop(); workflows.Wait() }()
		err = w.Serve(ctx, config.GetString("queue.default") == "rabbitmq")
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			return nil
		}
		return err
	},
}

// Private operator tooling, deliberately not an HTTP endpoint. Require a real
// app owner's current membership. Read step payloads from stdin, not argv.
var HarnessSubmit = &cobra.Command{
	Use: "harness-submit", Short: "Submit a private application run from JSON on stdin", Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		var in struct {
			WorkspaceID string           `json:"workspace_id"`
			AppID       string           `json:"app_id"`
			UserID      string           `json:"user_id"`
			RequestID   string           `json:"request_id"`
			Steps       []harness.Action `json:"steps"`
		}
		const limit = 5 << 20
		body, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), limit+1))
		if err != nil || len(body) > limit || !json.Valid(body) {
			return harness.ErrInvalid
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil {
			return harness.ErrInvalid
		}
		// Submission does not open object storage or execute any tools.
		r, err := harness.SubmitPrivate(cmd.Context(), database.DB, model.Scope{WorkspaceID: in.WorkspaceID, UserID: in.UserID, AppID: in.AppID}, in.RequestID, in.Steps)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]string{"run_id": r.ID, "status": r.Status, "error_code": r.ErrorCode})
	},
}

func InitHarness() error {
	if n, err := strconv.ParseInt(config.GetString("APP_SNOWFLAKE_MACHINE_ID"), 10, 64); err != nil || n < 1 || n > 1023 {
		return errors.New("set a distinct APP_SNOWFLAKE_MACHINE_ID for each concurrent process")
	}
	snowflake.InitSnowflakeNode()
	if snowflake.Node == nil {
		return errors.New("invalid APP_SNOWFLAKE_MACHINE_ID")
	}
	m := database.DB.Migrator()
	if !m.HasTable(&model.Run{}) || !m.HasTable(&model.Outbox{}) ||
		!m.HasTable(&attachment.File{}) || !m.HasTable(&attachment.Ref{}) || !m.HasTable(&attachment.Import{}) || !m.HasColumn(&file_policy.Policy{}, "ChatImageRetentionDays") || !m.HasTable(&model.AgentSession{}) ||
		!m.HasTable(&toolruntime.Invocation{}) || !m.HasTable(&mcp.Connection{}) || !m.HasTable(&mcp.Credential{}) ||
		!m.HasTable(&mcp.Tool{}) || !m.HasTable(&mcp.ToolVersion{}) || !m.HasTable(&mcp.DomainPolicy{}) ||
		!m.HasColumn(&mcp.Connection{}, "APIKeyHeader") ||
		!m.HasColumn(&model.Step{}, "Assignment") || !m.HasColumn(&model.Step{}, "PublicText") ||
		!m.HasColumn(&model.Step{}, "PublicThinking") ||
		!m.HasColumn(&plaza_chat_message.PlazaChatMessage{}, "RunID") {
		return errors.New("harness schema missing, run migrate up first")
	}
	return nil
}
