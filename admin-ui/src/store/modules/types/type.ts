import type {RouteRecordRaw} from "vue-router";

export interface Me {
    adminId: number
    username: string
    displayName: string
}

export interface userStateInter {
    me: Me | null
    menuRoutes: RouteRecordRaw[]
}
