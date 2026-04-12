import { Routes, Route, Navigate } from 'react-router-dom'
import { AuthProvider, useAuth } from '@/contexts/AuthContext'
import { WorkspaceProvider } from '@/contexts/WorkspaceContext'
import { ThemeProvider } from '@/contexts/ThemeContext'
import Layout from '@/layouts/Layout'
import Login from '@/pages/Login'
import Dashboard from '@/pages/Dashboard'
import Apps from '@/pages/Apps'
import Plaza from '@/pages/Plaza'
import PlazaChat from '@/pages/PlazaChat'
import Datasets from '@/pages/Datasets'
import Providers from '@/pages/Providers'
import Workspace from '@/pages/Workspace'
import AppDetail from '@/pages/AppDetail'
import WorkflowDetail from '@/pages/WorkflowDetail'
import DatasetDetail from '@/pages/DatasetDetail'
import DatasetCreate from '@/pages/DatasetCreate'
import DocumentDetail from './pages/DocumentDetail'
import Settings from '@/pages/Settings'

function ProtectedRoute({ children }: { children: React.ReactNode }) {
  const { isAuthenticated, loading } = useAuth()
  if (loading) return <div className="loading-screen">加载中...</div>
  if (!isAuthenticated) return <Navigate to="/login" replace />
  return <>{children}</>
}

function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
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
        <Route path="plaza/apps/:appId/chat" element={<PlazaChat />} />
        <Route path="apps" element={<Apps />} />
        <Route path="datasets" element={<Datasets />} />
        <Route path="providers" element={<Providers />} />
        <Route path="workspace" element={<Workspace />} />
        <Route path="settings" element={<Settings />} />
        <Route path="datasets/new" element={<DatasetCreate />} />
        <Route path="workspaces/:workspaceId/apps/:appId" element={<AppDetail />} />
        <Route path="workspaces/:workspaceId/apps/:appId/workflow" element={<WorkflowDetail />} />
        <Route path="workspaces/:workspaceId/datasets/:datasetId" element={<DatasetDetail />} />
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
    <AuthProvider>
      <ThemeProvider>
        <AppRoutes />
      </ThemeProvider>
    </AuthProvider>
  )
}
