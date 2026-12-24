import type { FailurePolicy } from '@/api/harness'
import Select from '@/components/Select'
import type { useHarnessRun } from './useHarnessRun'

export default function TaskPolicy({ task, id, disabled }: { task: ReturnType<typeof useHarnessRun>; id?: string; disabled?: boolean }) {
  return (
    <Select id={id} aria-label="本次任务失败时" title="本次任务失败时" className="hr-policy"
      disabled={disabled || task.active || task.busy} value={task.policy || ''}
      onChange={value => task.setPolicy((value || undefined) as FailurePolicy | undefined)}
      options={[
        { value: '', label: '沿用失败策略' },
        { value: 'required', label: '按角色重要程度处理' },
        { value: 'best_effort', label: '保留部分结果' },
        { value: 'fail_fast', label: '立即停止' },
      ]}
    />
  )
}
