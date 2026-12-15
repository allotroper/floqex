import { api, type ApiResponse } from './client'

export interface LoginPayload {
  login_id: string
  password: string
  captcha_id: string
  captcha_answer: string
}

export interface SignupByEmailPayload {
  email: string
  verify_code?: string
  captcha_id?: string
  captcha_answer?: string
  name: string
  password: string
  password_confirm: string
}

export interface CaptchaData {
  captcha_id: string
  captcha_image: string
}

export interface Workspace {
  id: string
  name: string
  type?: string
}

export interface User {
  id: string
  name: string
  email?: string
  workspaces?: Workspace[]
  must_change_password: boolean
}

export const authApi = {
  getCaptcha: () =>
    api.post<ApiResponse<CaptchaData>>('/v1/auth/verify/captcha'),

  sendEmailVerifyCode: (email: string, captchaId: string, captchaAnswer: string, purpose: 'signup' | 'change_email') =>
    api.post<ApiResponse<unknown>>('/v1/auth/verify/email', {
      email,
      purpose,
      captcha_id: captchaId,
      captcha_answer: captchaAnswer,
    }),

  loginByPassword: (payload: LoginPayload) =>
    api.post<ApiResponse<{ token: string; expires_in?: number }>>('/v1/auth/login/password', payload),

  signupByEmail: (payload: SignupByEmailPayload) =>
    api.post<ApiResponse<{ token?: string }>>('/v1/auth/signup/email', payload),

  isEmailExist: (email: string) =>
    api.post<ApiResponse<{ exist: boolean }>>('/v1/auth/signup/email/exist', { email }),

  refreshToken: () =>
    api.post<ApiResponse<{ token: string }>>('/v1/auth/login/refresh-token'),

  currentUser: () =>
    api.get<ApiResponse<User>>('/v1/user'),

  updateProfile: (payload: { name: string }) =>
    api.put<ApiResponse<User>>('/v1/user', payload),

  updateEmail: (payload: { email: string; verify_code: string }) =>
    api.put<ApiResponse<unknown>>('/v1/user/email', payload),

  updatePassword: (payload: { password: string; new_password: string; new_password_confirm: string }) =>
    api.put<ApiResponse<unknown>>('/v1/user/password', payload),
}
