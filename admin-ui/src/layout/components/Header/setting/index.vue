<template>
  <el-button circle icon="Refresh" @click="refresh"></el-button>
  <el-button circle icon="FullScreen" @click="fullScreen"></el-button>
  <el-button circle icon="Setting" @click="setting"></el-button>
  <img class="avatar" :src="avatar" alt="avatar">
  <el-dropdown>
        <span class="el-dropdown-link">
          {{ displayName }}
          <el-icon class="el-icon--right">
            <arrow-down/>
          </el-icon>
        </span>
    <template #dropdown>
      <el-dropdown-menu>
        <el-dropdown-item @click="openProfile">个人信息</el-dropdown-item>
        <el-dropdown-item @click="logout">退出登录</el-dropdown-item>
      </el-dropdown-menu>
    </template>
  </el-dropdown>
  <el-drawer v-model="drawer" title="系统设置">
    <el-form>
      <el-form-item label="主题颜色">
        <el-color-picker v-model="color" show-alpha @change="setColor"></el-color-picker>
      </el-form-item>
    </el-form>
  </el-drawer>
</template>

<script setup lang="ts">
import {computed, onMounted, ref} from "vue";
import {ArrowDown} from "@element-plus/icons-vue";
import useLayoutSettingStore from "@/store/modules/setting.ts";
import useUserStore from "@/store/modules/user.ts";
import {useRouter} from "vue-router";
import {ElNotification} from "element-plus";
import avatar from "@/assets/images/avatar.gif";

let layoutSettingStore = useLayoutSettingStore()
// 刷新
const refresh = () => {
  layoutSettingStore.refresh = !layoutSettingStore.refresh
}

let userStore = useUserStore()
const displayName = computed(() => userStore.me?.displayName || userStore.me?.username || '')
// 全屏
const fullScreen = () => {
  let full = document.documentElement
  if (!document.fullscreenElement) {
    full.requestFullscreen()
  } else {
    document.exitFullscreen()
  }
}

// 弹窗
let drawer = ref<boolean>(false)
// 主题颜色
let color = ref<string>('')
let html = document.documentElement

const setColor = () => {
  html.style.setProperty('--el-color-primary', color.value)
  localStorage.setItem('primary-color', color.value)
}

const setting = () => {
  drawer.value = true
}
onMounted(() => {
  init()
})
const init = () => {
  // 主题颜色
  color.value = localStorage.getItem('primary-color') || ''
  html.style.setProperty('--el-color-primary', color.value)
}

// 退出登录
let $router = useRouter()
const openProfile = () => {
  void $router.push('/profile')
}
const logout = async () => {
  try {
    await userStore.logout()
    ElNotification({
      title: '已退出登录',
      message: '您已成功退出系统',
      type: 'success'
    })
  } catch {
    // 请求层已提示错误；会话失效或退出失败都回到登录页
  } finally {
    userStore.clearMe()
    await $router.replace({path: '/login'})
  }
}
</script>

<style scoped lang="scss">
.avatar {
  width: 30px;
  height: 30px;
  border-radius: 50%;
  margin: 0 12px;
}

.el-dropdown-link {
  cursor: pointer;
}
</style>
