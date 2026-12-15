import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Check, ChevronLeft, ChevronRight, Copy, Plus, Search, UsersRound, X } from 'lucide-react'
import { errorText, request, type User } from './api'
import { LoadState, Message, Password, Toggle, useNotice } from './ui'

type Action = { kind: 'create' } | { kind: 'reset' | 'status'; user: User }
type UserList = { items: User[]; total: number }
const pageSize = 20

function GeneratedPassword({ value, close }: { value: string; close: () => void }) {
  const input = useRef<HTMLTextAreaElement>(null)
  const [result, setResult] = useState('')
  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      setResult('已复制')
    } catch {
      input.current?.select()
      setResult('请手动复制')
    }
  }
  return <>
    <h2 id="dialog-title">请保存生成的密码</h2>
    <p>密码仅在此处显示一次。请复制并安全地交给用户。</p>
    <div className="generated">
      <textarea ref={input} aria-label="随机密码" rows={2} readOnly value={value} onFocus={e => e.target.select()} />
      <button onClick={copy}><Copy size={15} />{result || '复制'}</button>
    </div>
    <div className="actions"><button className="primary" onClick={close}><Check size={16} />我已保存</button></div>
  </>
}

function UserDialog({ action, close, changed }: { action: Action; close: () => void; changed: (notice: string) => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [random, setRandom] = useState(true)
  const [force, setForce] = useState(true)
  const [generated, setGenerated] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const title = action.kind === 'create' ? '创建用户' : action.kind === 'reset' ? '重置密码' :
    action.user.disabled ? '启用用户' : '禁用用户'

  useEffect(() => {
    const el = dialog.current!
    el.showModal()
    return () => el.close()
  }, [])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    const fields = Object.fromEntries(new FormData(event.currentTarget))
    const password = String(fields.password || '')
    if (action.kind !== 'status' && !random &&
      (Array.from(password).length < 6 || new TextEncoder().encode(password).length > 72)) {
      return setError('密码至少 6 个字符，最多 72 字节。')
    }
    setBusy(true)
    setError('')
    try {
      if (action.kind === 'status') {
        await request('/users/' + action.user.id + '/status', 'PUT', { disabled: !action.user.disabled })
        changed(action.user.disabled ? '已启用用户' : '已禁用用户')
        close()
      } else {
        const path = action.kind === 'create' ? '/users' : '/users/' + action.user.id + '/reset-password'
        const result = await request<{ generated_password?: string }>(path, 'POST', {
          ...fields, must_change_password: force,
        })
        if (result.generated_password) {
          setGenerated(result.generated_password)
          changed('')
        } else {
          changed(action.kind === 'create' ? '用户已创建' : '密码已重置')
          close()
        }
      }
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return <dialog ref={dialog} className="panel modal" aria-labelledby="dialog-title" onCancel={e => {
    e.preventDefault()
    if (!busy && !generated) close()
  }}>
    {generated ? <GeneratedPassword value={generated} close={close} /> : <form onSubmit={submit}>
      <div className="heading">
        <h2 id="dialog-title">{title}</h2>
        <button className="plain" type="button" disabled={busy} aria-label="关闭" onClick={close}><X size={19} /></button>
      </div>
      <fieldset disabled={busy}>
        {action.kind === 'create' ? <>
          <label className="field">用户名<input required name="name" placeholder="3 到 20 位英文或数字"
            minLength={3} maxLength={20} pattern="[a-zA-Z0-9]{3,20}" autoComplete="off" /></label>
          <label className="field">邮箱<input required name="email" type="email" minLength={4} maxLength={30}
            placeholder="user@example.com" autoComplete="off" /></label>
        </> : <p className="subject">{action.user.name} · {action.user.email}</p>}
        {action.kind === 'status' ? <p>{action.user.disabled ?
          '启用后，用户可以重新登录，旧的登录凭据仍然无效。' :
          '禁用后，用户不能登录，所有设备的登录凭据将立即失效。已开始的工作流可继续运行。'}</p> : <>
          {action.kind === 'reset' && <p>重置密码后，该用户所有设备的登录凭据将立即失效。</p>}
          <div className="choices" role="group" aria-label="密码生成方式">
            <button type="button" aria-pressed={random} onClick={() => setRandom(true)}>随机生成密码</button>
            <button type="button" aria-pressed={!random} onClick={() => setRandom(false)}>手动设置密码</button>
          </div>
          {!random && <Password id="user-password" name="password" label="新密码" required
            autoComplete="new-password" placeholder="至少 6 个字符，最多 72 字节" />}
          <Toggle title="下次登录时必须修改密码" hint="用户改密后才可进入工作空间。" value={force} change={setForce} />
        </>}
        <Message>{error}</Message>
        <div className="actions">
          <button type="button" onClick={close}>取消</button>
          <button type="submit" className={action.kind === 'status' && !action.user.disabled ? 'danger' : 'primary'}>
            {busy ? '提交中…' : title}
          </button>
        </div>
      </fieldset>
    </form>}
  </dialog>
}

export default function UsersPage() {
  const [query, setQuery] = useState({ page: 1, keyword: '' })
  const [input, setInput] = useState('')
  const [list, setList] = useState<UserList>()
  const [error, setError] = useState('')
  const [action, setAction] = useState<Action>()
  const [notice, setNotice] = useNotice()

  useEffect(() => {
    let active = true
    setError('')
    setList(undefined)
    const params = new URLSearchParams({ keyword: query.keyword, page: String(query.page), per_page: String(pageSize) })
    request<UserList>('/users?' + params)
      .then(result => { if (active) setList(result) })
      .catch(err => { if (active) setError(errorText(err)) })
    return () => { active = false }
  }, [query])

  function updated(text: string) {
    if (action?.kind === 'create') {
      setInput('')
      setQuery({ page: 1, keyword: '' })
    } else {
      setQuery({ ...query })
    }
    setNotice(text)
  }

  return <main className="content users">
    <div className="heading">
      <h1>用户管理</h1>
      <button className="primary" onClick={() => setAction({ kind: 'create' })}><Plus size={17} />创建用户</button>
    </div>
    {notice}
    <section className="panel users-panel">
      <form className="search" onSubmit={e => { e.preventDefault(); setQuery({ keyword: input.trim(), page: 1 }) }}>
        <Search size={16} />
        <input type="search" placeholder="搜索用户名或邮箱" aria-label="搜索用户名或邮箱"
          value={input} onChange={e => setInput(e.target.value)} />
        <button type="submit">搜索</button>
      </form>
      {!list ? <LoadState error={error} retry={() => setQuery({ ...query })} /> :
        !list.total ? <div className="empty"><UsersRound size={32} />
          <strong>{query.keyword ? '没有匹配的用户' : '还没有普通用户'}</strong>
          <p>{query.keyword ? '请尝试其他用户名或邮箱。' : '点击「创建用户」添加第一个账号。'}</p>
        </div> : <>
          <table>
            <thead><tr><th>用户</th><th>账号状态</th><th>创建时间</th><th>操作</th></tr></thead>
            <tbody>{list.items.map(user => <tr key={user.id}>
              <td><strong>{user.name}</strong><small>{user.email}</small></td>
              <td><span className={'badge ' + (user.disabled ? 'off' : '')}>{user.disabled ? '已禁用' : '正常'}</span>
                {user.must_change_password && <small>下次登录需改密</small>}</td>
              <td className="date">{user.created_at ? new Date(user.created_at).toLocaleDateString('zh-CN') : '—'}</td>
              <td>
                <button className="plain" onClick={() => setAction({ kind: 'reset', user })}>重置密码</button>
                <button className={user.disabled ? 'plain' : 'plain negative'}
                  onClick={() => setAction({ kind: 'status', user })}>{user.disabled ? '启用' : '禁用'}</button>
              </td>
            </tr>)}</tbody>
          </table>
          <div className="pages">
            <span>共 {list.total} 位用户</span>
            <button aria-label="上一页" disabled={query.page <= 1} onClick={() => setQuery({ ...query, page: query.page - 1 })}>
              <ChevronLeft size={16} />
            </button>
            {query.page} / {Math.ceil(list.total / pageSize)}
            <button aria-label="下一页" disabled={query.page * pageSize >= list.total} onClick={() => setQuery({ ...query, page: query.page + 1 })}>
              <ChevronRight size={16} />
            </button>
          </div>
        </>}
    </section>
    {action && <UserDialog action={action} close={() => setAction(undefined)} changed={updated} />}
  </main>
}
