import {defineStore} from "pinia";
import {getMe, login as reqLogin, logout as reqLogout} from "@/api/admin/session";
import type {LoginRequest} from "@/api/admin/session";
import type {userStateInter} from "@/store/modules/types/type";
import {menuRoutes} from "@/router/routes";

const useUserStore = defineStore('user', {
    state: (): userStateInter => {
        return {
            me: null,
            menuRoutes
        }
    },
    actions: {
        // 当前管理员（GET /me）
        async fetchMe() {
            this.me = await getMe()
            return this.me
        },
        // 登录（POST /sessions）
        async login(data: LoginRequest) {
            const res = await reqLogin(data)
            this.me = {
                adminId: res.adminId,
                username: res.username,
                displayName: res.displayName
            }
            return res
        },
        // 退出登录（POST /sessions/logout）
        async logout() {
            await reqLogout()
            this.me = null
        },
        clearMe() {
            this.me = null
        }
    }
})
export default useUserStore
