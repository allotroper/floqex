package harnessconfig

// NewTemplate builds an independent team draft without workspace resource bindings.
func NewTemplate(id string) (Config, bool) {
	c := Config{
		Revision:      1,
		RootRole:      Role{ID: "root", Name: "主智能体", Required: true, Tools: []string{}},
		Roles:         []Role{},
		Delegations:   []Delegation{},
		Limits:        Limits{MaxSteps: 16, MaxDepth: 3, MaxChildren: 4},
		FailurePolicy: "required",
		Layout:        map[string]Position{},
	}

	switch id {
	case "":
		return c, true
	case "meeting_notes":
		c.RootRole.Prompt = "将用户提供的会议原文分别交给记录员和行动项整理员。核对两份结果，按讨论要点、已定事项、待办清单和待确认问题整理纪要。未提供会议内容时先请用户补充。"
		c.Roles = []Role{
			{ID: "recorder", Name: "记录员", Required: true, Prompt: "按议题提炼讨论要点、已达成的决定和仍有分歧的问题。区分建议与最终决定，确保每条结论都有原文依据。"},
			{ID: "planner", Name: "行动项整理员", Required: true, Prompt: "从会议原文提取明确的行动项，列出任务、负责人、截止时间和依赖事项。原文未明确的信息标为待确认，不自行推测。"},
		}
	case "proposal_review":
		c.RootRole.Prompt = "确认用户的方案、目标和约束，把这些资料分别交给方案评审员和风险分析员并行评审。综合两份意见，给出结论、依据和按优先级排列的改进建议，明确仍需验证的假设。"
		c.Roles = []Role{
			{ID: "reviewer", Name: "方案评审员", Required: true, Prompt: "对照目标逐项检查方案的资源、时间安排和交付标准。引用方案中的具体内容说明可行性，指出缺口并提出可执行的修改建议。"},
			{ID: "risk", Name: "风险分析员", Required: true, Prompt: "识别可能影响方案落地的关键风险。逐项说明触发条件、影响和应对措施，区分已有证据和待确认事项。"},
		}
	case "copywriting":
		c.RootRole.Prompt = "明确文案的受众、用途、核心信息和篇幅要求。先把完整需求与素材交给撰稿人，再把原始需求、素材和初稿一起交给审校员。根据审校意见定稿，给出可直接使用的文案，单列待核实的信息。"
		c.Roles = []Role{
			{ID: "writer", Name: "撰稿人", Required: true, Prompt: "根据受众和发布场景选择合适的语气，围绕核心信息撰写标题和正文。只使用提供的事实，缺失的数据或案例标为待补充。"},
			{ID: "editor", Name: "审校员", Required: true, Prompt: "对照原始需求和素材，逐项核对初稿中的事实、数字、语气和篇幅。标出缺乏依据的表述，精简重复内容并给出修订稿。"},
		}
	default:
		return Config{}, false
	}
	for _, role := range c.Roles {
		c.Delegations = append(c.Delegations, Delegation{From: c.RootRole.ID, To: role.ID})
	}
	return c, true
}
