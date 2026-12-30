import {http} from "@/utils/request";

export interface LoginRequest {
    username: string
    password: string
}

export interface LoginResponse {
    adminId: number
    username: string
    displayName: string
    csrfToken: string
    expiresAt: string
}

export interface MeResponse {
    adminId: number
    username: string
    displayName: string
}

// 登录失败由登录页内联展示后端 message，不走全局弹窗
export const login = (data: LoginRequest) => http.post<LoginResponse>('/sessions', data, {silent: true})

export const logout = () => http.post<{ loggedOut: boolean }>('/sessions/logout')

export const getMe = () => http.get<MeResponse>('/me')

export const updateProfile = (data: { displayName: string }) => http.patch<MeResponse>('/me', data)

export const changePassword = (data: { currentPassword: string; newPassword: string }) =>
    http.put<{ changed: boolean }>('/me/password', data)
