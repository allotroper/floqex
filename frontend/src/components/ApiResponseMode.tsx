import { useId } from 'react'
import { apiResponseMode, apiResponseOptions, type ApiResponseSettings } from '@/api/apiManagement'
import Checkbox from './Checkbox'
import Select from './Select'

const descriptions = {
  sync: '运行结束后一次返回完整回答。',
  async: '立即返回运行 ID。请用同一 API Key 查询结果，需授予 runs:read 权限。',
  sse: '逐步返回回答，以完成事件为准。',
}

export default function ApiResponseMode({ settings, disabled, onChange, steps }: {
  settings: ApiResponseSettings
  disabled?: boolean
  onChange: (flags: Required<ApiResponseSettings>) => void
  steps?: { checked: boolean; onChange: (checked: boolean) => void }
}) {
  const id = useId()
  const { value } = apiResponseMode(settings)
  const label = steps ? '响应方式' : 'API 响应方式'
  return <>
    <label htmlFor={id}>{label}</label>
    <Select id={id} aria-label={label} value={value} options={apiResponseOptions}
      disabled={disabled} onChange={mode => {
        const option = apiResponseOptions.find(item => item.value === mode)
        if (option) onChange(option.flags)
      }} />
    <small className="text-muted" style={{ display: 'block', marginTop: 5, fontSize: 12, lineHeight: 1.5 }}>
      {steps && value === 'async'
        ? '广场自动跟进任务。API 先返回运行 ID，查询结果需 runs:read 权限。'
        : descriptions[value]}发布后生效。
    </small>
    {steps && <div className="he-response-steps">
      <Checkbox label="输出过程节点内容" checked={steps.checked} disabled={disabled} onChange={steps.onChange} />
      <small>开启后，广场用户和授权的 API 调用方可查看步骤正文及模型提供的思考内容，请谨慎授权。关闭时仅输出最终结果，仍可处理审批。</small>
    </div>}
  </>
}
