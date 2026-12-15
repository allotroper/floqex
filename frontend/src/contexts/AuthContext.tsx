import { createContext, useContext, useState, useEffect, useCallback, type ReactNode } from 'react'
import {
  authApi,
  type User,
  type SignupByEmailPayload,
} from '@/api/auth'

interface AuthContextValue {
  user: User | null
  loading: boolean
  loginByPassword: (loginId: string, password: string, captchaId: string, captchaAnswer: string) => Promise<void>
  signupByEmail: (payload: SignupByEmailPayload) => Promise<void>
  refreshUser: () => Promise<void>
  logout: () => void
  isAuthenticated: boolean
}

const AuthContext = createContext<AuthContextValue | null>(null)

function setTokenAndFetchUser(token: string, fetchUser: () => Promise<void>) {
  localStorage.setItem('token', token)
  return fetchUser()
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [loading, setLoading] = useState(true)

  const fetchUser = useCallback(async () => {
    const token = localStorage.getItem('token')
    if (!token) {
      setUser(null)
      setLoading(false)
      return
    }
    try {
      const { data } = await authApi.currentUser()
      if (data.status === 0 && data.data && localStorage.getItem('token') === token) {
        setUser(data.data)
      }
    } catch (err) {
      if (localStorage.getItem('token') === token) {
        localStorage.removeItem('token')
        setUser(null)
      }
      throw err
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    fetchUser().catch(() => {})
    // Another tab may have signed out or switched users on this device.
    const onStorage = (event: StorageEvent) => {
      if (event.key === 'token' || event.key === null) window.location.reload()
    }
    window.addEventListener('storage', onStorage)
    return () => window.removeEventListener('storage', onStorage)
  }, [fetchUser])

  const loginByPassword = async (
    loginId: string,
    password: string,
    captchaId: string,
    captchaAnswer: string
  ) => {
    const { data } = await authApi.loginByPassword({
      login_id: loginId,
      password,
      captcha_id: captchaId,
      captcha_answer: captchaAnswer,
    })
    if (data.status === 0 && data.data?.token) {
      await setTokenAndFetchUser(data.data.token, fetchUser)
    } else {
      throw new Error(data.message || '登录失败')
    }
  }

  const signupByEmail = async (payload: SignupByEmailPayload) => {
    const { data } = await authApi.signupByEmail(payload)
    const resData = data.data as { token?: string } | undefined
    if (data.status === 0 && resData?.token) {
      await setTokenAndFetchUser(resData.token, fetchUser)
    } else {
      throw new Error(data.message || '注册失败')
    }
  }

  const logout = () => {
    localStorage.removeItem('token')
    setUser(null)
  }

  return (
    <AuthContext.Provider
      value={{
        user,
        loading,
        loginByPassword,
        signupByEmail,
        refreshUser: fetchUser,
        logout,
        isAuthenticated: !!user,
      }}
    >
      {children}
    </AuthContext.Provider>
  )
}

export function useAuth() {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth must be used within AuthProvider')
  return ctx
}
