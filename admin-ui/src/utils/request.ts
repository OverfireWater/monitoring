import axios, {AxiosError, type AxiosRequestConfig} from "axios";
import {ElMessage} from "element-plus";
import router from "@/router";
import pinia from "@/store";
import useUserStore from "@/store/modules/user";

export interface Envelope<T = unknown> {
    code: number
    message: string
    data?: T
    requestId?: string
}

export class ApiError extends Error {
    status: number
    code: number

    constructor(status: number, code: number, message: string) {
        super(message)
        this.status = status
        this.code = code
    }
}

export interface RequestConfig extends AxiosRequestConfig {
    // 调用方自行展示错误（如登录页内联提示）时不再弹全局消息
    silent?: boolean
}

export function errorMessage(err: unknown): string {
    return err instanceof ApiError ? err.message : String(err)
}

function csrfToken(): string {
    const m = document.cookie.match(/(?:^|; )mn_csrf=([^;]*)/)
    return m ? decodeURIComponent(m[1]) : ''
}

const service = axios.create({
    baseURL: import.meta.env.VITE_APP_BASE_API,
    timeout: 10000
})

// 写请求从 mn_csrf Cookie 取双提交令牌；不使用 token 头、不写 localStorage
service.interceptors.request.use((config) => {
    const method = (config.method ?? 'get').toUpperCase()
    if (method !== 'GET' && method !== 'HEAD') {
        config.headers['X-CSRF-Token'] = csrfToken()
    }
    return config
})

service.interceptors.response.use(
    // 解包 Envelope 后直接返回 data，调用方用 http.get<T>() 取业务类型
    (response): any => {
        const body = response.data as Envelope
        if (body.code === 0) return body.data
        const message = body.message || `HTTP ${response.status}`
        ElMessage.error(message)
        return Promise.reject(new ApiError(response.status, body.code, message))
    },
    (error: AxiosError<Envelope>) => {
        const status = error.response?.status ?? 0
        const body = error.response?.data
        const message = body?.message || error.message || '请求失败'
        if (status === 401) {
            const userStore = useUserStore(pinia)
            userStore.clearMe()
            // /me 的 401 由路由守卫带 redirect 跳转（见 permission.ts）；会话中途失效时在此跳转
            if (error.config?.url !== '/me' && router.currentRoute.value.matched.length > 0 && router.currentRoute.value.path !== '/login') {
                void router.replace({path: '/login', query: {redirect: router.currentRoute.value.fullPath}})
            }
        } else if (!(error.config as RequestConfig | undefined)?.silent) {
            ElMessage.error(message)
        }
        return Promise.reject(new ApiError(status, body?.code ?? -1, message))
    }
)

export const http = {
    get: <T>(url: string, config?: RequestConfig) => service.get<T, T>(url, config),
    post: <T>(url: string, data?: unknown, config?: RequestConfig) => service.post<T, T>(url, data, config),
    put: <T>(url: string, data?: unknown, config?: RequestConfig) => service.put<T, T>(url, data, config),
    patch: <T>(url: string, data?: unknown, config?: RequestConfig) => service.patch<T, T>(url, data, config),
    delete: <T>(url: string, config?: RequestConfig) => service.delete<T, T>(url, config)
}

export default service
