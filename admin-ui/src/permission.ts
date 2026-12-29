// 路由鉴权（5 号 M2）：未登录 → /login?redirect=...；已登录访问 /login → /
import router from "@/router";
import nprogress from 'nprogress'
import 'nprogress/nprogress.css'
import useUserStore from "@/store/modules/user";
import setting from "@/setting";
import pinia from "@/store";

const userStore = useUserStore(pinia)
nprogress.configure({showSpinner: false})

router.beforeEach(async (to) => {
    const title = typeof to.meta.title === 'string' ? to.meta.title : ''
    document.title = title ? `${setting.title}-${title}` : setting.title
    nprogress.start()
    if (to.path === '/login') {
        if (userStore.me) return {path: '/'}
        // 刷新后内存态丢失：Cookie 仍有效时访问登录页应回到首页
        try {
            await userStore.fetchMe()
            return {path: '/'}
        } catch {
            return true
        }
    }
    if (!userStore.me) {
        try {
            await userStore.fetchMe()
        } catch {
            return {path: '/login', query: {redirect: to.fullPath}}
        }
    }
    return true
})

router.afterEach(() => {
    nprogress.done()
})
