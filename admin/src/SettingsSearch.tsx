import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { Search, X } from 'lucide-react'
import { useNavigate } from 'react-router-dom'

const settings = [
  {
    label: '开放用户注册',
    category: '策略规则',
    path: '/settings#registration-enabled',
    keywords: '公开注册 自助注册 新用户 关闭注册 开放注册 signup sign up registration',
  },
  {
    label: '注册时验证邮箱',
    category: '策略规则',
    path: '/settings#registration-verification',
    keywords: '邮箱验证 邮件验证 邮箱验证码 六位验证码 验证码 OTP email verification',
  },
  {
    label: '服务器地址',
    category: '服务器地址',
    path: '/settings/server#server-url',
    keywords: '公网地址 对外地址 域名 端口 主机 协议 外部 API 请求文档 文档与调试 基础地址 server url host http https',
  },
  {
    label: 'API 前缀',
    category: '服务器地址',
    path: '/settings/server#server-prefix',
    keywords: '接口前缀 路径前缀 API前缀 地址前缀 自定义路径 网关 反向代理 直连 gateway prefix api_prefix',
  },
  {
    label: '邮件配置来源',
    category: '邮件服务',
    path: '/settings/mail#mail-service',
    keywords: '后台配置 环境变量 清空配置 停用邮件 启用邮件 环境配置 mail source smtp',
  },
  {
    label: 'SMTP 配置',
    category: '邮件服务',
    path: '/settings/mail#mail-service',
    keywords: '邮件配置 邮件服务器 邮箱服务器 邮箱端口 发件地址 发件人 用户名 授权码 密码 host port smtp',
  },
  {
    label: '发送测试邮件',
    category: '邮件服务',
    path: '/settings/mail#mail-test',
    keywords: '邮件测试 测试收件地址 测试发信 test email smtp',
  },
  {
    label: '单文件大小上限',
    category: '文件管理',
    path: '/settings/files#max-file-size',
    keywords: '上传文件大小限制 单个文件 知识库 文档 工作空间 file size limit upload',
  },
  {
    label: '默认分块大小',
    category: '文件管理',
    path: '/settings/files#chunk-size',
    keywords: '文件上传 分片大小 切片 工作空间 chunk size upload',
  },
  {
    label: '启用图片和文件输入',
    category: '文件管理',
    path: '/settings/files#chat-images-enabled',
    keywords: '图片 文件 文档 广场 PDF Word Excel TXT 对话 上传 多图 消息 开关 启用 关闭 工作流 智能体 环境变量 image input',
  },
  {
    label: '附件适用范围',
    category: '文件管理',
    path: '/settings/files#chat-images-scope',
    keywords: '图片 文档 广场 工作空间 指定 全部 范围 开放 工作流 智能体 workspace',
  },
  {
    label: '附件数量上限',
    category: '文件管理',
    path: '/settings/files#chat-attachment-count',
    keywords: '对话 消息 最多几个 附件数量 文件列表 上传 广场 调试 API',
  },
  {
    label: '单个文件大小上限',
    category: '文件管理',
    path: '/settings/files#chat-file-size',
    keywords: '对话 附件 单文件大小 容量 限制 上传 广场 调试 API',
  },
  {
    label: '全部附件总大小上限',
    category: '文件管理',
    path: '/settings/files#chat-total-size',
    keywords: '对话文件 总大小 容量 限制 上传 广场 调试 API',
  },
  {
    label: '已发送附件保留天数',
    category: '文件管理',
    path: '/settings/files#chat-image-retention',
    keywords: '图片 文档 广场 消息 聊天 附件 对话 过期 保留 工作流 智能体 image retention',
  },
  {
    label: '后台用户名',
    category: '后台用户',
    path: '/settings/account#admin-username-settings',
    keywords: '账号信息 账户 管理员账号 管理员用户名 后台账号 username admin',
  },
  {
    label: '修改密码',
    category: '后台用户',
    path: '/settings/account#admin-password-settings',
    keywords: '后台密码 管理员密码 改密 新密码 密码修改 password',
  },
]

function normalize(value: string) {
  return value.normalize('NFKC').toLowerCase().trim()
}

export default function SettingsSearch() {
  const navigate = useNavigate()
  const listId = useId()
  const input = useRef<HTMLInputElement>(null)
  const activeOption = useRef<HTMLLIElement>(null)
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)

  const term = normalize(query)
  const words = term.split(/[\s,，、]+/).filter(Boolean)
  const matchesLabel = (label: string) => {
    const text = normalize(label)
    return words.every(word => text.includes(word))
  }
  const matches = words.length ? settings.filter(item => {
    const text = normalize(`${item.label} ${item.category} ${item.keywords}`)
    return words.every(word => text.includes(word))
  }).sort((a, b) => Number(matchesLabel(b.label)) - Number(matchesLabel(a.label))) : []
  const showResults = open && words.length > 0
  const showOptions = showResults && matches.length > 0

  useEffect(() => {
    if (showOptions) activeOption.current?.scrollIntoView({ block: 'nearest' })
  }, [active, showOptions])

  function choose(path: string) {
    setQuery('')
    setActive(0)
    setOpen(false)
    navigate(path)
  }

  function onKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing) return
    if (event.key === 'Escape' && showResults) {
      event.preventDefault()
      setOpen(false)
      return
    }
    if (!matches.length) return
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      const direction = event.key === 'ArrowDown' ? 1 : -1
      setOpen(true)
      setActive(current => showOptions ? (current + direction + matches.length) % matches.length :
        direction > 0 ? 0 : matches.length - 1)
    } else if (event.key === 'Enter' && showOptions) {
      event.preventDefault()
      choose(matches[active].path)
    }
  }

  return <div className="settings-search" onBlur={event => {
    if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false)
  }}>
    <div className="settings-search-control">
      <Search size={18} aria-hidden="true" />
      <input
        ref={input}
        role="combobox"
        aria-label="搜索设置"
        aria-autocomplete="list"
        aria-expanded={showOptions}
        aria-controls={showOptions ? listId : undefined}
        aria-activedescendant={showOptions ? `${listId}-${active}` : undefined}
        placeholder="搜索设置"
        value={query}
        onFocus={() => setOpen(true)}
        onChange={event => {
          setQuery(event.target.value)
          setActive(0)
          setOpen(true)
        }}
        onKeyDown={onKeyDown}
      />
      {query && <button className="plain" type="button" aria-label="清空搜索" onClick={() => {
        setQuery('')
        setActive(0)
        setOpen(false)
        input.current?.focus()
      }}><X size={16} aria-hidden="true" /></button>}
    </div>
    {showResults && <div className="settings-search-results">
      {showOptions ? <ul id={listId} role="listbox" aria-label="设置搜索结果">
        {matches.map((item, index) => <li
          key={item.label}
          id={`${listId}-${index}`}
          ref={index === active ? activeOption : undefined}
          role="option"
          aria-selected={index === active}
          className="settings-search-option"
          onMouseDown={event => event.preventDefault()}
          onMouseMove={() => setActive(index)}
          onClick={() => choose(item.path)}
        >
          <span>{item.label}</span>
          <span>{item.category}</span>
        </li>)}
      </ul> : <div className="settings-search-empty" role="status">未找到相关设置</div>}
    </div>}
  </div>
}
