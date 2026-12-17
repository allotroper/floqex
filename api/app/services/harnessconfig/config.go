// Package harnessconfig manages private team drafts and immutable releases.
package harnessconfig

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/harness"
	"gorm.io/gorm"
)

var (
	ErrDenied           = errors.New("无权访问该智能体")
	ErrInvalid          = errors.New("智能体配置无效")
	ErrConflict         = errors.New("草稿已更新，请重新加载后再操作")
	ErrModelUnavailable = errors.New("请选择当前工作空间内可用的语言模型")
	ErrNotPublished     = errors.New("智能体尚未发布")
)

type Config struct {
	Revision      int64               `json:"revision"`
	RootRole      Role                `json:"root_role"`
	Roles         []Role              `json:"roles"`
	Delegations   []Delegation        `json:"delegations"`
	Limits        Limits              `json:"limits"`
	FailurePolicy string              `json:"failure_policy"`
	Layout        map[string]Position `json:"layout"`
}

type Role struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Prompt         string   `json:"prompt"`
	ProviderID     string   `json:"provider_id"`
	ModelID        string   `json:"model_id"`
	Tools          []string `json:"tools"`
	Required       bool     `json:"required"`
	AllowTemporary bool     `json:"allow_temporary,omitempty"`
	AppID          string   `json:"app_id,omitempty"`
	VersionID      string   `json:"version_id,omitempty"`
	FollowLatest   bool     `json:"follow_latest,omitempty"`
}

type Limits struct {
	MaxSteps    int `json:"max_steps"`
	MaxDepth    int `json:"max_depth"`
	MaxChildren int `json:"max_children"`
}

type Delegation struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func initial() Config {
	return Config{Revision: 1, RootRole: Role{ID: "root", Name: "主智能体", Required: true, Tools: []string{"quote"}},
		Roles: []Role{}, Delegations: []Delegation{}, Limits: Limits{MaxSteps: 16, MaxDepth: 3, MaxChildren: 4}, FailurePolicy: "required", Layout: map[string]Position{}}
}

func validID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

var roleID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

func invalid(reason string) error { return fmt.Errorf("%w，%s", ErrInvalid, reason) }

// A blank model pair is valid in progress. Runtime copies materialize inherited
// references without changing the stored draft or resolving credentials.
func (c *Config) validate(db *gorm.DB, scope harness.Scope, runnable, checkReferences bool) error {
	l := c.Limits
	if c.Revision < 1 || l.MaxSteps < 1 || l.MaxSteps > 64 || l.MaxDepth < 1 || l.MaxDepth > 8 || l.MaxChildren < 1 || l.MaxChildren > 16 {
		return invalid("请检查草稿版本、步数、层级和子任务限制")
	}
	switch c.FailurePolicy {
	case "required", "best_effort", "fail_fast":
	default:
		return invalid("请选择失败处理策略")
	}
	if c.RootRole.ID != "root" || len(c.Roles) > 16 {
		return invalid("需要一个主角色，子角色最多 16 个")
	}
	if c.Roles == nil {
		c.Roles = []Role{}
	}
	if c.Delegations == nil {
		c.Delegations = []Delegation{}
	}
	if c.Layout == nil {
		c.Layout = map[string]Position{}
	}
	ids := map[string]Role{}
	checked := map[[2]string]bool{}
	for i := -1; i < len(c.Roles); i++ {
		r := &c.RootRole
		if i >= 0 {
			r = &c.Roles[i]
		}
		if !roleID.MatchString(r.ID) || ids[r.ID].ID != "" || strings.TrimSpace(r.Name) == "" || utf8.RuneCountInString(r.Name) > 128 || utf8.RuneCountInString(r.Prompt) > 16384 {
			return invalid("角色标识需唯一，名称为 1–128 字符，提示词最多 16384 字符")
		}
		ids[r.ID] = *r
		if r.Tools == nil {
			r.Tools = []string{}
		}
		if r.AppID != "" {
			if i < 0 || r.AllowTemporary || r.Prompt != "" || r.ProviderID != "" || r.ModelID != "" || len(r.Tools) > 0 {
				return invalid("已发布智能体只能配置引用、名称和必需标记")
			}
			// Only a newly saved fixed reference may omit its version.
			lookup := *r
			if !runnable && !r.FollowLatest && r.VersionID == "" {
				lookup.FollowLatest = true
			}
			if !validReference(scope, lookup) {
				return invalid("智能体引用或版本无效")
			}
			if checkReferences {
				_, id, err := Resolve(db, scope, lookup)
				if err != nil {
					return err
				}
				if !r.FollowLatest {
					r.VersionID = id
				}
			}
			continue
		}
		if r.VersionID != "" || r.FollowLatest {
			return invalid("本地角色不能指定应用版本")
		}
		if len(r.Tools) > 1 || len(r.Tools) == 1 && r.Tools[0] != "quote" {
			return invalid("角色工具必须来自可用工具列表且不能重复")
		}
		if r.ProviderID == "" && r.ModelID == "" {
			if !runnable {
				continue
			}
			r.ProviderID, r.ModelID = c.RootRole.ProviderID, c.RootRole.ModelID
		}
		if !validID(r.ProviderID) || !validID(r.ModelID) {
			return ErrModelUnavailable
		}
		key := [2]string{r.ProviderID, r.ModelID}
		if checked[key] {
			continue
		}
		var n int64
		err := db.Table("core_providers AS p").Joins("JOIN core_provider_models AS m ON m.provider_id=p.id").
			Where("p.workspace_id=? AND p.id=? AND p.is_available=? AND m.id=? AND m.is_available=? AND m.model_type=?", scope.WorkspaceID, r.ProviderID, true, r.ModelID, true, "llm").Count(&n).Error
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrModelUnavailable
		}
		checked[key] = true
	}
	for id, p := range c.Layout {
		if ids[id].ID == "" || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) || math.IsNaN(p.X) || math.IsNaN(p.Y) {
			return invalid("布局包含未知角色或无效坐标")
		}
	}
	return c.validateGraph(ids)
}

// A shared child is allowed. Evaluate its longest path, not just its first visit.
func (c Config) validateGraph(ids map[string]Role) error {
	edges := map[Delegation]bool{}
	out := map[string][]string{}
	degree := map[string]int{}
	for _, e := range c.Delegations {
		if ids[e.From].ID == "" || ids[e.To].ID == "" || ids[e.From].AppID != "" || e.From == e.To || e.To == "root" || edges[e] {
			return invalid("委派关系包含未知角色、重复边或非法目标")
		}
		edges[e] = true
		out[e.From] = append(out[e.From], e.To)
		degree[e.To]++
		if len(out[e.From]) > c.Limits.MaxChildren {
			return invalid("同一角色的委派数量超限")
		}
	}
	queue := []string{"root"}
	depth := map[string]int{}
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		for _, next := range out[id] {
			depth[next] = max(depth[next], depth[id]+1)
			if depth[next] > c.Limits.MaxDepth {
				return invalid("委派深度超限")
			}
			degree[next]--
			if degree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	if len(queue) != len(ids) {
		return invalid("委派图中存在环或无法从主角色到达的角色")
	}
	return nil
}
