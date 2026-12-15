import { RefreshCw } from 'lucide-react'
import { useId } from 'react'

type Props = {
  src: string
  value: string
  onChange: (answer: string) => void
  onRefresh: () => void
  required?: boolean
}

export default function CaptchaField({ src, value, onChange, onRefresh, required = true }: Props) {
  const id = useId()
  return (
    <div className="form-group">
      <label htmlFor={id}>图形验证码</label>
      <div className="auth-captcha">
        <input
          id={id}
          value={value}
          autoComplete="off"
          onChange={event => onChange(event.target.value)}
          placeholder="请输入验证码"
          maxLength={6}
          required={required}
        />
        <button type="button" onClick={onRefresh} title="刷新验证码" aria-label="刷新验证码">
          {src && <img src={src} alt="验证码" />}
          <RefreshCw size={16} />
        </button>
      </div>
    </div>
  )
}
