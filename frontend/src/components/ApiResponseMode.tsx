import { useId } from 'react'
import { apiResponseMode, apiResponseOptions, type ApiResponseSettings } from '@/api/apiManagement'
import Select from './Select'

const descriptions = {
  sync: '运行结束后一次返回完整回答。',
  async: '立即返回运行 ID。请用同一 API Key 查询结果，需授予 runs:read 权限。',
  sse: '逐步返回回答，以完成事件为准。',
}

export default function ApiResponseMode({ settings, disabled, onChange }: {
  settings: ApiResponseSettings
  disabled?: boolean
  onChange: (flags: Required<ApiResponseSettings>) => void
}) {
  const id = useId()
  const { value } = apiResponseMode(settings)
  return <>
    <label htmlFor={id}>API 响应方式</label>
    <Select id={id} aria-label="API 响应方式" value={value} options={apiResponseOptions}
      disabled={disabled} onChange={mode => {
        const option = apiResponseOptions.find(item => item.value === mode)
        if (option) onChange(option.flags)
      }} />
    <small className="text-muted" style={{ display: 'block', marginTop: 5, fontSize: 12, lineHeight: 1.5 }}>
      {descriptions[value]}发布后生效。
    </small>
  </>
}
