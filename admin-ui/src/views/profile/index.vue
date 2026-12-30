<template>
  <el-card shadow="never">
    <template #header>个人信息</template>
    <el-alert v-if="err" :title="err" type="error" :closable="false" class="page-alert"></el-alert>
    <el-alert v-if="msg" :title="msg" type="success" :closable="false" class="page-alert"></el-alert>

    <h3 class="section-title">基本信息</h3>
    <el-form label-width="96px" class="profile-form">
      <el-form-item label="用户名">
        <el-input :model-value="me?.username ?? ''" disabled style="width: 280px"></el-input>
      </el-form-item>
      <el-form-item label="显示名称">
        <el-input v-model="displayName" maxlength="64" show-word-limit placeholder="请输入显示名称"
                  style="width: 280px"></el-input>
        <div class="hint">显示在右上角，修改后立即生效。</div>
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :loading="savingName" @click="saveName">保存显示名称</el-button>
      </el-form-item>
    </el-form>

    <el-divider></el-divider>

    <h3 class="section-title">修改口令</h3>
    <el-form label-width="96px" class="profile-form" @submit.prevent>
      <el-form-item label="当前口令">
        <el-input v-model="pwd.current" type="password" show-password autocomplete="current-password"
                  style="width: 280px"></el-input>
      </el-form-item>
      <el-form-item label="新口令">
        <el-input v-model="pwd.next" type="password" show-password autocomplete="new-password"
                  style="width: 280px" placeholder="8–72 位"></el-input>
      </el-form-item>
      <el-form-item label="确认新口令">
        <el-input v-model="pwd.confirm" type="password" show-password autocomplete="new-password"
                  style="width: 280px"></el-input>
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :loading="savingPwd" @click="savePassword">修改口令</el-button>
        <span class="hint inline">修改后当前会话保持登录，其他设备上的登录会被退出。</span>
      </el-form-item>
    </el-form>
  </el-card>
</template>

<script setup lang="ts">
import {computed, onMounted, reactive, ref} from "vue";
import {ElMessage} from "element-plus";
import {changePassword, updateProfile} from "@/api/admin/session";
import {errorMessage} from "@/utils/request";
import useUserStore from "@/store/modules/user";

const userStore = useUserStore()
const me = computed(() => userStore.me)

const err = ref('')
const msg = ref('')
const displayName = ref('')
const savingName = ref(false)
const savingPwd = ref(false)
const pwd = reactive({current: '', next: '', confirm: ''})

onMounted(async () => {
  try {
    if (!userStore.me) await userStore.fetchMe()
    displayName.value = userStore.me?.displayName ?? ''
  } catch (e) {
    err.value = errorMessage(e)
  }
})

const saveName = async () => {
  err.value = ''
  msg.value = ''
  const name = displayName.value.trim()
  if (!name) {
    err.value = '显示名称不能为空'
    return
  }
  if ([...name].length > 64) {
    err.value = '显示名称不能超过 64 个字符'
    return
  }
  savingName.value = true
  try {
    await updateProfile({displayName: name})
    await userStore.fetchMe()
    displayName.value = userStore.me?.displayName ?? name
    msg.value = '显示名称已保存'
    ElMessage.success('显示名称已保存')
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    savingName.value = false
  }
}

const savePassword = async () => {
  err.value = ''
  msg.value = ''
  if (!pwd.current) {
    err.value = '请输入当前口令'
    return
  }
  if (pwd.next.length < 8 || pwd.next.length > 72) {
    err.value = '新口令长度需为 8–72 位'
    return
  }
  if (pwd.next !== pwd.confirm) {
    err.value = '两次输入的新口令不一致'
    return
  }
  if (pwd.next === pwd.current) {
    err.value = '新口令不能与当前口令相同'
    return
  }
  savingPwd.value = true
  try {
    await changePassword({currentPassword: pwd.current, newPassword: pwd.next})
    pwd.current = ''
    pwd.next = ''
    pwd.confirm = ''
    msg.value = '口令已修改；当前会话保持登录，其他设备上的登录已退出'
    ElMessage.success('口令已修改')
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    savingPwd.value = false
  }
}
</script>

<style scoped lang="scss">
.page-alert {
  margin-bottom: 16px;
}

.section-title {
  margin: 4px 0 18px;
  font-size: 15px;
  font-weight: 600;
}

.profile-form {
  max-width: 640px;
}

.hint {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  line-height: 1.5;
  margin-top: 6px;
}

.hint.inline {
  margin: 0 0 0 12px;
}
</style>
