import type {RouteRecordRaw} from "vue-router";

// 菜单与布局子路由共用同一份定义（5 号 M3：菜单数据取 Layout children 的 meta）
export const menuRoutes: RouteRecordRaw[] = [
    {
        path: '/overview',
        name: 'Overview',
        component: () => import('@/views/overview/index.vue'),
        meta: {
            title: '概览',
            hidden: false,
            icon: 'HomeFilled'
        }
    },
    {
        path: '/devices',
        name: 'Devices',
        component: () => import('@/views/devices/index.vue'),
        meta: {
            title: '设备',
            hidden: false,
            icon: 'Monitor'
        }
    },
    {
        path: '/clients',
        name: 'Clients',
        component: () => import('@/views/clients/index.vue'),
        meta: {
            title: '客户端准入',
            hidden: false,
            icon: 'User'
        }
    },
    {
        path: '/audit',
        name: 'Audit',
        component: () => import('@/views/audit/index.vue'),
        meta: {
            title: '审计',
            hidden: false,
            icon: 'Document'
        }
    },
    {
        path: '/settings',
        name: 'Settings',
        component: () => import('@/views/settings/index.vue'),
        meta: {
            title: '设置',
            hidden: false,
            icon: 'Setting'
        }
    },
    {
        path: '/profile',
        name: 'Profile',
        component: () => import('@/views/profile/index.vue'),
        meta: {
            title: '个人信息',
            hidden: true,
            icon: 'User'
        }
    }
]

// 常量路由（5 号 M3）
export const constantRoutes: RouteRecordRaw[] = [
    {
        path: '/login',
        component: () => import('@/views/login/index.vue'),
        name: 'Login',
        meta: {
            title: '登录',
            hidden: true
        }
    },
    {
        path: '/',
        component: () => import('@/layout/index.vue'),
        name: 'Layout',
        meta: {
            title: '',
            hidden: false
        },
        redirect: '/overview',
        children: menuRoutes
    },
    {
        path: '/404',
        component: () => import('@/views/404/index.vue'),
        name: '404',
        meta: {
            title: '404',
            hidden: true
        }
    },
    {
        path: '/:pathMatch(.*)*',
        redirect: '/404',
        name: 'any',
        meta: {
            title: '任意路由',
            hidden: true
        }
    }
]
