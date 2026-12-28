package workflowruntime

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	deepmemory "github.com/allotroper/floqex/api/library/deepcore/memory"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/code"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/intent_recognition"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_write"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/output_message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
	"gorm.io/gorm"
)

type snapshot struct {
	spec  Spec
	graph *workflow.Graph
	start *Start
}

// LoadGraph always decodes a fresh instance. Even callers using a legacy
// inline release must not share runtime context or mutated input values.
func LoadGraph(release core_app_release.CoreAppRelease) (*workflow.Graph, error) {
	var payload struct {
		Workflow struct {
			Graph *workflow.Graph `json:"graph"`
		} `json:"workflow"`
	}
	if release.OverrideConfigs == nil || json.Unmarshal(*release.OverrideConfigs, &payload) != nil || payload.Workflow.Graph == nil {
		return nil, ErrConfiguration
	}
	return payload.Workflow.Graph, nil
}

func decode(release core_app_release.CoreAppRelease) (snapshot, error) {
	g, err := LoadGraph(release)
	if err != nil || g.ValidateReturnFields() != nil || g.ValidateAttachmentSources() != nil {
		return snapshot{}, ErrConfiguration
	}
	entry, err := PublishedStart(*release.OverrideConfigs)
	if err != nil {
		return snapshot{}, err
	}
	s := snapshot{graph: g, start: entry}
	s.spec.AcceptsImages = AcceptsImages(g)
	s.spec.AcceptsFiles = AcceptsFiles(g)
	if len(entry.FileFields) > 0 {
		s.spec.AcceptsImages = forwardingTarget(entry.FileFields, true) != nil
		s.spec.AcceptsFiles = forwardingTarget(entry.FileFields, false) != nil
	}
	s.spec.AcceptsDocuments = AcceptsDocuments(g)
	s.spec.Inputs = []Field{}
	s.spec.Outputs = []Field{}
	for _, f := range entry.Fields {
		s.spec.Inputs = append(s.spec.Inputs, f.Field)
	}
	output := false
	for _, node := range g.Nodes {
		switch n := node.(type) {
		case *start.Node, *llm.Node, *memory_read.Node, *intent_recognition.Node, *file_read.Node:
		case *code.Node:
			// The sandbox has no network or writable host volumes. Legacy
			// executable source controlled through inputs is never accepted.
			if strings.TrimSpace(n.Code) == "" {
				return snapshot{}, ErrConfiguration
			}
		case *knowledge_base.Node:
			if strings.TrimSpace(n.DatabaseID) == "" {
				return snapshot{}, ErrConfiguration
			}
		case *memory_write.Node:
			s.spec.Writes = true
		case *output_message.Node:
			output = true
			for _, f := range n.ReturnFields {
				s.spec.Outputs = append(s.spec.Outputs, Field{Name: f.Name, Type: string(f.Type)})
			}
		default:
			// Legacy conversation/message nodes access unscoped IDs.
			// New node kinds also need an explicit side effect review.
			return snapshot{}, ErrConfiguration
		}
	}
	if !output {
		return snapshot{}, ErrConfiguration
	}
	return s, nil
}

func validID(id string) bool {
	v, err := strconv.ParseInt(id, 10, 64)
	return err == nil && v > 0 && strconv.FormatInt(v, 10) == id
}

type versionRow struct{ AppID, Name, Description, VersionID, Snapshot string }

func versions(db *gorm.DB, workspaceID string, ids ...string) *gorm.DB {
	modes := []string{"", core_app.AppModeWorkflow}
	q := db.Table("core_apps AS a").
		Select("a.id AS app_id,a.name,a.description,v.id AS version_id,v.snapshot").
		Joins("JOIN core_app_releases AS r ON r.workspace_id=a.workspace_id AND r.app_id=a.id").
		Joins("JOIN core_app_versions AS v ON v.workspace_id=a.workspace_id AND v.app_id=a.id AND v.mode=?", core_app.AppModeWorkflow).
		Where("a.workspace_id=? AND a.mode IN ? AND r.mode IN ? AND r.enabled=?", workspaceID, modes, modes, true)
	if len(ids) == 0 {
		return q.Where("v.id=r.version_id")
	}
	return q.Joins("JOIN core_app_versions AS active ON active.id=r.version_id AND active.workspace_id=a.workspace_id AND active.app_id=a.id AND active.mode=v.mode").Where("v.id IN ?", ids)
}

// CheckVersions rechecks every active dependency without loading graph data.
func CheckVersions(db *gorm.DB, workspaceID string, specs map[string]Spec) error {
	if len(specs) == 0 {
		return nil
	}
	if !validID(workspaceID) {
		return ErrConfiguration
	}
	ids := make([]string, 0, len(specs))
	for id, s := range specs {
		if id != s.VersionID || !validID(id) || !validID(s.AppID) {
			return ErrConfiguration
		}
		ids = append(ids, id)
	}
	var rows []struct{ AppID, VersionID string }
	if err := versions(db, workspaceID, ids...).Select("a.id AS app_id,v.id AS version_id").Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != len(specs) {
		return ErrConfiguration
	}
	for _, row := range rows {
		if specs[row.VersionID].AppID != row.AppID {
			return ErrConfiguration
		}
	}
	return nil
}

func (row versionRow) decode() (snapshot, error) {
	if !validID(row.VersionID) || !validID(row.AppID) {
		return snapshot{}, ErrConfiguration
	}
	raw := json.RawMessage(row.Snapshot)
	s, err := decode(core_app_release.CoreAppRelease{OverrideConfigs: &raw})
	if err != nil {
		return snapshot{}, err
	}
	s.spec.AppID, s.spec.VersionID, s.spec.Name, s.spec.Description = row.AppID, row.VersionID, row.Name, row.Description
	return s, nil
}

// A pinned version may be older than the active release, but cannot bypass
// disabling or deleting that release. No inline/draft fallback for Harness.
func load(db *gorm.DB, workspaceID, appID, versionID string) (snapshot, error) {
	if !validID(workspaceID) || !validID(appID) || (versionID != "" && !validID(versionID)) {
		return snapshot{}, ErrConfiguration
	}
	var row versionRow
	var ids []string
	if versionID != "" {
		ids = []string{versionID}
	}
	q := versions(db, workspaceID, ids...).Where("a.id=?", appID)
	err := q.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return snapshot{}, ErrConfiguration
	}
	if err != nil {
		return snapshot{}, err
	}
	return row.decode()
}

// Catalog lists only enabled current versions. An unsupported legacy snapshot
// must not block selection of the other workflows in this space.
func Catalog(db *gorm.DB, workspaceID string) ([]Spec, error) {
	if !validID(workspaceID) {
		return nil, ErrConfiguration
	}
	var rows []versionRow
	if err := versions(db, workspaceID).Order("a.name,a.id").Find(&rows).Error; err != nil {
		return nil, err
	}
	specs := make([]Spec, 0, len(rows))
	for _, row := range rows {
		s, err := row.decode()
		if errors.Is(err, ErrConfiguration) {
			continue
		}
		if err != nil {
			return nil, err
		}
		specs = append(specs, s.spec)
	}
	return specs, nil
}

func Inspect(db *gorm.DB, workspaceID, appID, versionID string) (Spec, error) {
	s, err := load(db, workspaceID, appID, versionID)
	return s.spec, err
}

// PinSkills resolves auto-followed skill versions into the run checkpoint.
// Fixed skill versions remain in the immutable workflow snapshot.
func PinSkills(db *gorm.DB, workspaceID, appID, versionID, memberID string, versions map[string]string) error {
	if versions == nil || versionID == "" {
		return ErrConfiguration
	}
	s, err := load(db, workspaceID, appID, versionID)
	if err != nil {
		return err
	}
	return s.graph.PreparePinnedSkills(db, workspaceID, memberID, versions)
}

// Prepare is shared with the standalone API. That endpoint owns its original
// response mode, key authorization, idempotency and streaming protocol.
func Prepare(db *gorm.DB, release core_app_release.CoreAppRelease, in Request) (*workflow.Graph, *Start, error) {
	s, err := decode(release)
	if err != nil {
		return nil, nil, err
	}
	if err = s.bind(db, in, ""); err != nil {
		return nil, nil, err
	}
	return s.graph, s.start, nil
}

func (s snapshot) bind(db *gorm.DB, in Request, scope string) error {
	if err := s.start.checkForwarding(in); err != nil {
		return err
	}
	if err := bindImages(db, s.graph, in.WorkspaceID, in.ImageAccess, in.LoadImages); err != nil {
		return err
	}
	if err := BindFiles(s.graph, in.LoadFiles); err != nil {
		return err
	}
	inputs, err := s.start.customInputs(in.Inputs)
	if err != nil {
		return err
	}
	workflow.UpsertInput(inputs, "text", in.Text)
	workflow.UpsertInput(inputs, "conversation_id", in.ConversationID)
	if workflow.AssignStartNodeInputs(s.graph, inputs) != 1 {
		return ErrConfiguration
	}
	workflow.AssignGraphRunContext(s.graph, workflow.RunContext{WorkspaceID: in.WorkspaceID, AppID: in.AppID, UserID: in.UserID})
	for _, node := range s.graph.Nodes {
		switch n := node.(type) {
		case *memory_read.Node:
			n.UserScoped, n.MemoryScope = true, scope
			n.Inputs = workflow.UpsertInput(n.Inputs, "source_id", in.ConversationID)
		case *memory_write.Node:
			n.UserScoped, n.MemoryScope = true, scope
			n.Inputs = workflow.UpsertInput(n.Inputs, "source_id", in.ConversationID)
		case *llm.Node:
			if len(n.SkillBindings) > 0 {
				if in.MemberID == "" {
					return ErrConfiguration
				}
				n.UserID = in.MemberID
			}
		}
	}
	versions := maps.Clone(in.SkillVersions)
	if versions == nil {
		versions = make(map[string]string)
	}
	if err = s.graph.PreparePinnedSkills(db, in.WorkspaceID, in.MemberID, versions); err != nil {
		return ErrConfiguration
	}
	if in.SkillVersions != nil && !maps.Equal(in.SkillVersions, versions) {
		return ErrConfiguration
	}
	return nil
}

func RunOptions(appID, runID string) workflow.RunOption {
	return workflow.RunOption{Workers: 1, PerNodeTimeout: 30 * time.Second, CancelOnFirstError: true, LiteralStartInputs: true, RunID: runID, WorkflowID: appID}
}

// Execute waits for graph completion even if its standalone API is asynchronous
// or streaming. Neither partial text nor reasoning events leave this call.
func Execute(ctx context.Context, db *gorm.DB, in Request) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if in.VersionID == "" || in.UserID == "" || in.ConversationID == "" || in.RunID == "" {
		return Result{}, ErrConfiguration
	}
	db = db.WithContext(ctx)
	s, err := load(db, in.WorkspaceID, in.AppID, in.VersionID)
	if err != nil {
		return Result{}, err
	}
	// Preserve the numeric source IDs used by memory storage. A distinct
	// namespace isolates both memory layers from direct workflow callers.
	digest := sha256.Sum256([]byte(in.MemoryScope + "\x00" + in.UserID))
	// UserScope also excludes the private data from shared memory management.
	// The 31-byte scope fits existing varchar(32) columns.
	scope := deepmemory.UserScope("h:" + base64.RawURLEncoding.EncodeToString(digest[:18]))
	if err = s.bind(db, in, scope); err != nil {
		return Result{}, err
	}
	r := workflow.RunGraph(ctx, *s.graph, RunOptions(in.AppID, in.RunID), nil)
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	if r.Err != nil {
		return Result{}, ErrRun
	}
	out := Result{Text: workflow.AssistantOutputText(*s.graph, r), Fields: r.Fields}
	if out.Text == "" && len(out.Fields) == 0 {
		return Result{}, ErrRun
	}
	return out, nil
}
