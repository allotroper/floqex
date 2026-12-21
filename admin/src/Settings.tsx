import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { ArrowLeft, ArrowRight, Check, FolderOpen, Mail as MailIcon, Send, Server, SlidersHorizontal, UserRound, UserRoundPlus } from 'lucide-react'
import { NavLink, Outlet, useLocation } from 'react-router-dom'
import { ApiError, errorText, request, type Mail, type Settings } from './api'
import { LoadState, Message, Password, Toggle, useNotice } from './ui'
import SettingsSearch from './SettingsSearch'
import ServerFields, { automaticServer, externalBase, sameServer, serverInput } from './ServerFields'

const steps = ['注册策略', '邮件服务', '服务器地址', '确认设置']
const sources = { environment: '环境变量', database: '后台配置', disabled: '清空配置' }
const labels = { policy: '策略', mail: '邮件设置', server: '服务器地址' }
type SettingsSection = 'setup' | keyof typeof labels

export function SettingsLayout() {
  const { hash, key } = useLocation()
  const details = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const area = details.current
    if (!area || !hash) return

    function revealSetting() {
      const target = document.getElementById(hash.slice(1))
      if (!target || !area?.contains(target)) return false
      target.focus({ preventScroll: true })
      target.scrollIntoView({ block: 'nearest' })
      return true
    }

    if (revealSetting()) return
    // The tabs render their controls after loading saved settings.
    const observer = new MutationObserver(() => { if (revealSetting()) observer.disconnect() })
    observer.observe(area, { childList: true, subtree: true })
    return () => observer.disconnect()
  }, [hash, key])

  return <main className="content settings-page">
    <div className="settings-header">
      <h1>设置</h1>
      <SettingsSearch />
    </div>
    <div className="settings-layout">
      <nav className="settings-nav" aria-label="设置分类">
        <NavLink to="/settings" end><SlidersHorizontal size={17} aria-hidden="true" />策略规则</NavLink>
        <NavLink to="/settings/server"><Server size={17} aria-hidden="true" />服务器地址</NavLink>
        <NavLink to="/settings/mail"><MailIcon size={17} aria-hidden="true" />邮件服务</NavLink>
        <NavLink to="/settings/files"><FolderOpen size={17} aria-hidden="true" />文件管理</NavLink>
        <NavLink to="/settings/account"><UserRound size={17} aria-hidden="true" />后台用户</NavLink>
      </nav>
      <div className="settings-details" ref={details}><Outlet /></div>
    </div>
  </main>
}

type Draft = Omit<Mail, 'source' | 'password_set' | 'port'> & { port: string; password: string }
type SubmitMail = { source: Mail['source'] } | (Omit<Draft, 'port' | 'password'> & { source: 'database'; port: number; password?: string })

function mailDraft(mail: Mail): Draft {
  return {
    host: mail.host || '',
    port: String(mail.port || 465),
    username: mail.username || '',
    password: '',
    from_name: mail.from_name || '',
    from_address: mail.from_address || '',
  }
}

function keepPassword(mail: Mail, draft: Draft) {
  return mail.source === 'database' && mail.password_set && mail.host === draft.host.trim() &&
    mail.port === Number(draft.port) && mail.username === draft.username.trim()
}

function mailPayload(mail: Mail, source: Mail['source'], draft: Draft): SubmitMail | undefined {
  if (source !== 'database') return mail.source === source ? undefined : { source }
  if (mail.source === 'database' && !draft.password && draft.host === mail.host && Number(draft.port) === mail.port &&
    draft.username === mail.username && draft.from_address === mail.from_address && draft.from_name === mail.from_name) return
  return {
    source, host: draft.host.trim(), port: Number(draft.port), username: draft.username.trim(),
    password: draft.password || undefined,
    from_address: draft.from_address.trim(), from_name: draft.from_name.trim(),
  }
}

function MailFields({ mail, draft, update }: { mail: Mail; draft: Draft; update: (value: Draft) => void }) {
  function field(key: keyof Draft) {
    return { value: draft[key], onChange: (e: React.ChangeEvent<HTMLInputElement>) => update({ ...draft, [key]: e.target.value }) }
  }
  return <div className="fields">
    <label className="field">SMTP 服务器
      <input {...field('host')} required placeholder="smtp.example.com" autoComplete="off" />
    </label>
    <label className="field">端口
      <input {...field('port')} type="number" min={1} max={65535} required />
    </label>
    <label className="field">SMTP 用户名
      <input {...field('username')} autoComplete="off" placeholder="免认证时留空" required={!!draft.password} />
    </label>
    <Password {...field('password')} id="smtp-password" label="SMTP 密码" autoComplete="new-password"
      required={!!draft.username.trim() && !keepPassword(mail, draft)}
      placeholder={keepPassword(mail, draft) ? '已设置，留空保留原密码' : '输入密码或授权码'} />
    <label className="field">发件地址
      <input {...field('from_address')} type="email" required placeholder="service@example.com" />
    </label>
    <label className="field">发件人名称
      <input {...field('from_name')} placeholder="Floqex" />
    </label>
  </div>
}

function TestMail({ mail, setBusy }: { mail?: SubmitMail; setBusy: (busy: boolean) => void }) {
  const [to, setTo] = useState('')
  const [result, setResult] = useState('')
  const [sending, setSending] = useState(false)
  useEffect(() => setResult(''), [mail])
  async function test() {
    setSending(true)
    setBusy(true)
    try {
      await request('/settings/mail/test', 'POST', { to: to.trim(), mail })
      setResult('ok')
    } catch (err) {
      setResult(errorText(err))
    } finally {
      setSending(false)
      setBusy(false)
    }
  }
  return <div id="mail-test" className="test-mail" tabIndex={-1}>
    <label className="field">测试收件地址（选填）
      <input value={to} inputMode="email" onChange={e => { setResult(''); setTo(e.target.value) }}
        onKeyDown={e => {
          if (e.key === 'Enter') {
            e.preventDefault()
            if (to.trim() && !sending) void test()
          }
        }}
        placeholder="输入接收测试邮件的邮箱" />
    </label>
    <button type="button" disabled={!to.trim() || sending} onClick={test}>
      <Send size={15} />{sending ? '发送中…' : '发送测试邮件'}
    </button>
    {result && <Message success={result === 'ok'}>{result === 'ok' ? '测试邮件已发送，请检查收件箱。' : result}</Message>}
  </div>
}

function Editor({ current, section, saved, reload }: {
  current: Settings
  section: SettingsSection
  saved: (value: Settings) => void
  reload: () => void
}) {
  const { mail } = current
  const [step, setStep] = useState(0)
  const [registration, setRegistration] = useState(current.registration_enabled)
  const [verification, setVerification] = useState(current.email_verification_required)
  const [source, setSource] = useState(mail.source)
  const [draft, setDraft] = useState(() => mailDraft(mail))
  const [serverDraft, setServerDraft] = useState(current.server ?? automaticServer)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  const progressRef = useRef<HTMLDivElement>(null)
  const stepChanged = useRef(false)

  const setup = section === 'setup'
  const showPolicy = section === 'policy' || (setup && step === 0)
  const showMail = section === 'mail' || (setup && step === 1)
  const showServer = section === 'server' || (setup && step === 2)
  const review = setup && step === steps.length - 1
  const missingMail = source === 'disabled' || (source === 'environment' && mail.source === source &&
    (!mail.host || !mail.port || !mail.from_address))
  const payload = useMemo(() => mailPayload(mail, source, draft), [mail, source, draft])
  const server = serverInput(serverDraft)
  const policyChanged = registration !== current.registration_enabled || verification !== current.email_verification_required
  const changed = section === 'server' ? typeof server !== 'string' && !sameServer(current.server ?? automaticServer, server)
    : section === 'mail' ? payload !== undefined : policyChanged
  const blocked = conflict || (!setup && !changed) || (showServer && typeof server === 'string')

  useEffect(() => {
    if (stepChanged.current) {
      progressRef.current?.focus()
      stepChanged.current = false
    }
  }, [step])

  function moveToStep(next: number) {
    stepChanged.current = true
    setError('')
    setStep(next)
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (busy || blocked) return
    setError('')
    if (setup && !review) {
      moveToStep(step + 1)
      return
    }
    const address = setup || section === 'server' ? server : undefined
    if (typeof address === 'string') return setError(address)
    setBusy(true)
    try {
      const result = await request<Settings>(setup ? '/setup/complete' : '/settings', setup ? 'POST' : 'PUT', {
        revision: current.revision,
        registration_enabled: registration,
        email_verification_required: verification,
        mail: setup || section === 'mail' ? payload : undefined,
        server: address,
      })
      if (address && (!result?.initialized || result.revision !== current.revision + 1 || !sameServer(result.server, address))) {
        setConflict(true)
        setError('未能确认服务器地址已保存。请检查服务端版本并重新加载设置。')
        return
      }
      saved(result)
    } catch (err) {
      setConflict(err instanceof ApiError && err.status === 409)
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return <form onSubmit={submit}>
    {setup && <div className="setup-progress" ref={progressRef} role="group" tabIndex={-1}
      aria-label={`第 ${step + 1} 步，共 ${steps.length} 步，${steps[step]}`}>
      <p className="setup-step-count">第 {step + 1} 步，共 {steps.length} 步</p>
      <progress className="setup-track" max={steps.length} value={step + 1} aria-label="初始化步骤进度" />
      <ol className="setup-steps">
        {steps.map((label, index) => <li key={label} aria-current={step === index ? 'step' : undefined}>
          {step > index && <Check size={14} aria-label="已完成" />}
          {label}
        </li>)}
      </ol>
    </div>}
    <fieldset disabled={busy}>
      {showPolicy && <section className="panel">
        <h2><UserRoundPlus />注册策略</h2>
        <Toggle id="registration-enabled" title="开放用户注册" hint="关闭后，仅管理员可以在后台创建普通用户。"
          value={registration} change={setRegistration} />
        <Toggle id="registration-verification" title="注册时验证邮箱" hint="新用户需要填写邮件中的六位验证码。" disabled={!registration}
          value={verification} change={setVerification} />
      </section>}

      {showMail && <section id="mail-service" className="panel" tabIndex={-1}>
        <h2><MailIcon />邮件服务 <span className="tag">选填</span></h2>
        <p>{setup ? '选择邮件配置来源，也可以稍后在「邮件服务」标签中修改。' :
          '选择配置来源并保存，后续邮件将使用新的设置。'}</p>
        <div className="choices" role="group" aria-label="邮件配置来源">
          {(Object.keys(sources) as Mail['source'][]).map(key =>
            <button key={key} type="button" aria-pressed={source === key}
              onClick={() => { setSource(key); setError('') }}>{sources[key]}</button>)}
        </div>
        {source === 'database' && <>
          <MailFields mail={mail} draft={draft} update={setDraft} />
          {mail.password_set && !keepPassword(mail, draft) &&
            <p className="hint">更换配置来源、服务器、端口或用户名后，需要重新填写 SMTP 凭据。</p>}
        </>}
        {source === 'environment' && (
          mail.source !== source ? <p className="hint">保存后将移除后台配置，恢复使用容器的环境变量。</p> :
          !missingMail ? <dl>
            <div><dt>SMTP 服务器</dt><dd>{mail.host}:{mail.port}</dd></div>
            <div><dt>发件地址</dt><dd>{mail.from_address}</dd></div>
          </dl> : <p className="hint">环境变量中尚未配置 MAIL。可选择「后台配置」手动填写。</p>
        )}
        {source === 'disabled' && <p className="hint">{mail.source === source ?
          '邮件服务已停用。选择「环境变量」可恢复使用容器中的配置。' :
          '保存后清空后台邮件配置，并停用环境变量中的邮件服务。'}</p>}
        {!missingMail ? <TestMail mail={payload} setBusy={setBusy} /> : !setup &&
          <p id="mail-test" className="hint mail-test-unavailable" tabIndex={-1}>配置邮件服务后可发送测试邮件。</p>}
      </section>}

      {showServer && <ServerFields draft={serverDraft} value={server}
        update={draft => { setServerDraft(draft); if (!conflict) setError('') }} />}

      {review && typeof server !== 'string' && <section className="panel">
        <h2><Check />确认设置</h2>
        <p>完成初始化后，前台将按以下设置开放使用。</p>
        <dl>
          <div><dt>公开注册</dt><dd>{registration ? '开放' : '关闭'}</dd></div>
          <div><dt>注册时验证邮箱</dt><dd>{!registration ? '不适用' : verification ? '六位验证码' : '不验证'}</dd></div>
          <div><dt>邮件服务</dt><dd>{missingMail ? '未配置 MAIL' : source === 'database' ? draft.host : '使用环境变量'}</dd></div>
          <div className="setup-server"><dt>服务器地址</dt>
            <dd>{server.url ? <code>{new URL(server.url).origin}</code> : '自动沿用前台 API 地址'}</dd>
          </div>
          {server.url && <div className="setup-server"><dt>API 前缀</dt><dd><code>{server.api_prefix}</code></dd></div>}
          <div className="setup-server"><dt>外部 API 基础地址</dt><dd><code>{externalBase(server)}</code></dd></div>
        </dl>
        {!registration && <p className="hint">请在初始化完成后前往「用户管理」，创建首个普通账号。</p>}
      </section>}

      {registration && verification && missingMail && !showServer && (!setup || step !== 0) &&
        <p className="hint warning">可以继续保存。配置邮件服务前，新用户获取验证码时会看到「未配置 MAIL」，无法完成注册。</p>}
      <Message>{error}</Message>
      <div className="actions">
        {conflict && <button type="button" onClick={reload}>重新加载设置</button>}
        {setup && step > 0 && !conflict && <button type="button" onClick={() => moveToStep(step - 1)}>
          <ArrowLeft size={16} />上一步
        </button>}
        <button className="primary" type="submit" disabled={blocked}>
          {!setup ? '保存' + labels[section] : review ? '完成初始化' : showMail && missingMail ? '跳过并继续' : '下一步'}
          {setup && !review && <ArrowRight size={16} />}
        </button>
      </div>
    </fieldset>
  </form>
}

export default function SettingsPage({ section, refresh }: { section: SettingsSection; refresh: () => void }) {
  const setup = section === 'setup'
  const [current, setCurrent] = useState<Settings>()
  const [error, setError] = useState('')
  const [notice, setNotice] = useNotice()

  async function load() {
    setError('')
    setCurrent(undefined)
    try {
      const settings = await request<Settings>('/settings')
      if (settings.initialized === setup) return refresh()
      setCurrent(settings)
    } catch (err) {
      setError(errorText(err))
    }
  }

  useEffect(() => { void load() }, [])

  function saved(value: Settings) {
    if (setup) return refresh()
    setCurrent(value)
    setNotice(labels[section] + '已保存')
  }

  const content = <>
    {notice}
    {current ? <Editor key={current.revision} section={section} current={current} saved={saved} reload={load} /> :
      <LoadState error={error} retry={load} />}
  </>

  return setup ? <main className="content">
    <h1>初始化 Floqex</h1>
    {content}
  </main> : content
}
