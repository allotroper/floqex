import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import SiteFooter from '@/components/SiteFooter'

export default function Dashboard() {
  const { user } = useAuth()
  const { workspaces, currentId, setCurrent } = useWorkspace()
  const current = workspaces.find((w) => w.id === currentId)
  const greetName = user?.name?.trim() || '朋友'

  let main: ReactNode

  if (!currentId) {
    if (workspaces.length === 0) {
      main = (
        <>
          <p className="dashboard-welcome">欢迎回来，{greetName}。下面帮你完成入门第一步。</p>
          <div className="page-header">
            <h1>开始使用</h1>
            <p className="page-header-desc">
              你还不在任何工作空间中。工作空间用于隔离成员、智能体与知识库；加入或创建后即可在顶部切换。
            </p>
          </div>
          <div className="dashboard-guide-card">
            <h2 className="dashboard-guide-title">下一步</h2>
            <ol className="dashboard-steps">
              <li>若已有邀请码，点击下方「通过邀请码加入」在工作空间页输入即可；若暂无邀请码，请联系空间管理员。</li>
              <li>加入成功后会自动切换为刚加入的工作空间，并回到主页；之后也可在顶部「选择工作空间」随时切换。</li>
            </ol>
            <div className="dashboard-guide-actions">
              <Link to="/workspace" className="btn btn-primary">
                前往工作空间
              </Link>
              <Link to="/workspace" state={{ openJoin: true }} className="btn btn-secondary">
                通过邀请码加入
              </Link>
            </div>
          </div>
        </>
      )
    } else {
      main = (
        <>
          <p className="dashboard-welcome">欢迎回来，{greetName}。选定空间后即可开始创作。</p>
          <div className="page-header">
            <h1>选择工作空间</h1>
            <p className="page-header-desc">
              许多功能会针对「当前工作空间」生效。请先在顶部工具栏点击「选择工作空间」展开列表，或直接在下方点选一个空间。
            </p>
          </div>
          <div className="dashboard-guide-card">
            <h2 className="dashboard-guide-title">你的空间</h2>
            <p className="text-muted dashboard-guide-hint">选择后将留在主页，可从下方或左侧导航进入各模块。</p>
            <div className="dashboard-ws-grid">
              {workspaces.map((w) => (
                <button key={w.id} type="button" className="dashboard-ws-tile" onClick={() => setCurrent(w.id)}>
                  <span className="dashboard-ws-tile__name">{w.name}</span>
                  <span className="dashboard-ws-tile__cta">进入此空间</span>
                </button>
              ))}
            </div>
            <p className="text-muted dashboard-guide-hint" style={{ marginTop: '1rem' }}>
              需要进入他人团队？前往{' '}
              <Link to="/workspace" state={{ openJoin: true }}>
                工作空间
              </Link>
              使用邀请码加入，成功后会自动切换到该空间。
            </p>
          </div>
        </>
      )
    }
  } else {
    main = (
      <>
        <p className="dashboard-welcome">欢迎回来，{greetName}。祝你今天用得顺手。</p>
        <div className="page-header">
          <div className="page-header-title-row">
            <h1>主页</h1>
          </div>
          <p className="page-header-desc">
            当前工作空间为「{current?.name ?? '未命名'}」。可从下方入口跳转，或使用左侧导航与顶部模块菜单。
          </p>
        </div>

        <section className="dashboard-section" aria-labelledby="dash-quick">
          <h2 id="dash-quick" className="dashboard-section-title">
            快速入口
          </h2>
          <div className="home-modules">
            <Link to="/plaza" className="home-module-card home-module-card--plaza">
              <div className="home-module-card__title">广场</div>
              <div className="home-module-card__desc">浏览本空间已发布的智能体，打开即可对话体验。</div>
            </Link>
            <Link to="/apps" className="home-module-card home-module-card--apps">
              <div className="home-module-card__title">智能体</div>
              <div className="home-module-card__desc">创建与编辑智能体，管理发布与调试。</div>
            </Link>
            <Link to="/datasets" className="home-module-card home-module-card--datasets">
              <div className="home-module-card__title">知识库</div>
              <div className="home-module-card__desc">上传与管理文档，供智能体检索引用。</div>
            </Link>
            <Link to="/providers" className="home-module-card home-module-card--providers">
              <div className="home-module-card__title">模型供应</div>
              <div className="home-module-card__desc">配置可用的模型与 API。</div>
            </Link>
            <Link to="/workspace" className="home-module-card home-module-card--workspace">
              <div className="home-module-card__title">工作空间</div>
              <div className="home-module-card__desc">查看成员、邀请码与你在本空间中的权限。</div>
            </Link>
          </div>
        </section>

        <section className="dashboard-section" aria-labelledby="dash-tips">
          <h2 id="dash-tips" className="dashboard-section-title">
            使用顺序建议
          </h2>
          <ol className="dashboard-tips">
            <li>在「模型供应」中确认至少有一个可用模型。</li>
            <li>在「智能体」里搭建智能体应用，需要时关联「知识库」中的资料。</li>
            <li>发布到「广场」后，团队成员即可从广场进入对话。</li>
          </ol>
        </section>
      </>
    )
  }

  return (
    <div className="page dashboard-page">
      {main}
      <SiteFooter className="site-footer--dashboard" />
    </div>
  )
}
