// 旧版 normal 智能体仍从工作流编辑器打开。
export function agentModeLabel(mode?: string) {
  return mode === 'harness' ? 'Agent' : '工作流'
}
