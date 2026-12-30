import { lazy } from 'react'
import { Routes, Route, Navigate } from 'react-router-dom'
import { AuthProvider, useAuth } from '@/contexts/AuthContext'
import { WorkspaceProvider } from '@/contexts/WorkspaceContext'
import { ThemeProvider } from '@/contexts/ThemeContext'
import type { Bootstrap } from '@/api/meta'
import DeploymentGate from '@/components/auth/DeploymentGate'
import ChangePassword from '@/components/auth/ChangePassword'
import Layout from '@/layouts/Layout'
import Login from '@/pages/Login'
import Dashboard from '@/pages/Dashboard'
import Apps from '@/pages/Apps'
import Datasets from '@/pages/Datasets'
import Providers from '@/pages/Providers'
import Workspace from '@/pages/Workspace'
import AppDetail from '@/pages/AppDetail'
import DatasetDetail from '@/pages/DatasetDetail'
import DatasetCreate from '@/pages/DatasetCreate'
import DocumentDetail from './pages/DocumentDetail'
import Settings from '@/pages/Settings'

const Plaza = lazy(() => import('@/pages/Plaza'))
const WorkflowDetail = lazy(() => import('@/pages/WorkflowDetail'))
const HarnessDetail = lazy(() => import('@/pages/HarnessDetail'))
const McpPage = lazy(() => import('@/pages/mcp/McpPage'))
const SkillsPage = lazy(() => import('@/pages/skills/SkillsPage'))
const ApiManagement = lazy(() => import('@/pages/api-management/ApiManagement'))

function ProtectedRoute({ children }: { children: React.ReactNode }) {
  const { isAuthenticated } = useAuth()
  if (!isAuthenticated) return <Navigate to="/login" replace />
  return <>{children}</>
}

function AppRoutes({ settings, refresh }: { settings: Bootstrap; refresh: () => void }) {
  const { user, loading } = useAuth()
  if (loading) return <div className="loading-screen">加载中...</div>
  if (user?.must_change_password) return <ChangePassword />
  return (
    <Routes>
      <Route path="/login" element={<Login settings={settings} refresh={refresh} />} />
      <Route
        path="/"
        element={
          <ProtectedRoute>
            <WorkspaceProvider>
              <Layout />
            </WorkspaceProvider>
          </ProtectedRoute>
        }
      >
        <Route index element={<Navigate to="/dashboard" replace />} />
        <Route path="dashboard" element={<Dashboard />} />
        <Route path="plaza" element={<Plaza />} />
        <Route path="plaza/apps/:appId/chat" element={<Plaza />} />
        <Route path="apps" element={<Apps />} />
        <Route path="datasets" element={<Datasets />} />
        <Route path="mcp" element={<McpPage />} />
        <Route path="mcp/approvals" element={<McpPage approvals />} />
        <Route path="skills" element={<SkillsPage />} />
        <Route path="providers" element={<Providers />} />
        <Route path="api-management" element={<ApiManagement />} />
        <Route path="api-management/docs" element={<ApiManagement docs />} />
        <Route path="workspace" element={<Workspace />} />
        <Route path="settings" element={<Settings />} />
        <Route path="datasets/new" element={<DatasetCreate />} />
        <Route path="workspaces/:workspaceId/apps/:appId" element={<AppDetail />} />
        <Route path="workspaces/:workspaceId/apps/:appId/workflow" element={<WorkflowDetail />} />
        <Route path="workspaces/:workspaceId/apps/:appId/harness" element={<HarnessDetail />} />
        <Route path="workspaces/:workspaceId/datasets/:datasetId" element={<DatasetDetail />} />
        <Route path="workspaces/:workspaceId/datasets/:datasetId/images/upload" element={<DatasetDetail mode="upload" />} />
        <Route
          path="workspaces/:workspaceId/datasets/:datasetId/documents/:documentId"
          element={<DocumentDetail />}
        />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}

export default function App() {
  return (
    <ThemeProvider>
      <DeploymentGate>
        {(settings, refresh) => (
          <AuthProvider>
            <AppRoutes settings={settings} refresh={refresh} />
          </AuthProvider>
        )}
      </DeploymentGate>
    </ThemeProvider>
  )
}
