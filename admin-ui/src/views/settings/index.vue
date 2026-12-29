<template>
  <el-card shadow="never">
    <template #header>设置</template>
    <el-alert v-if="err" :title="err" type="error" :closable="false" class="page-alert"></el-alert>
    <el-form v-loading="loading" label-position="top" class="settings-form">
      <el-form-item v-for="k in keys" :key="k" :label="LABELS[k] ?? k">
        <el-input v-model="values[k]"></el-input>
      </el-form-item>
    </el-form>
    <el-button type="primary" :loading="saving" @click="save">保存</el-button>
    <el-alert v-if="msg" :title="msg" type="success" :closable="false" class="save-msg"></el-alert>
  </el-card>
</template>

<script setup lang="ts">
import {onMounted, reactive, ref} from "vue";
import {ElMessage} from "element-plus";
import {getSettings, updateSettings} from "@/api/admin/settings";
import {errorMessage} from "@/utils/request";
import {confirmAction} from "@/utils/confirm";

// 沿用旧版说明文案（5 号 M4）
const LABELS: Record<string, string> = {
  'client.enroll.mode': '准入模式（review / auto）——仅记录：14 号定为全端人工审核，auto 不生效',
  'client.ticket.ttl_seconds': '票据有效期（秒，60–3600）——即时生效（60 秒缓存）',
  'admin.login.rate_limit': '登录限流（次数/窗口秒，如 10/600）——仅记录：当前固定 10 次/10 分钟',
  'audit.retention_days': '审计保留天数（7–3650）——仅记录：清理用 cmd/audit-clean -days'
}

const loading = ref(false)
const saving = ref(false)
const err = ref('')
const msg = ref('')
const keys = ref<string[]>([])
const values = reactive<Record<string, string>>({})

const load = async () => {
  loading.value = true
  err.value = ''
  try {
    const d = await getSettings()
    for (const key of Object.keys(values)) delete values[key]
    for (const it of d.items ?? []) values[it.key] = it.value
    keys.value = (d.items ?? []).map((it) => it.key)
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)

const save = async () => {
  if (!(await confirmAction('确认保存设置？'))) return
  err.value = ''
  msg.value = ''
  saving.value = true
  try {
    // 与旧版一致：提交页面已知的 4 个设置键（后端已修复 setting.update 审计 target_id 长度）
    const known: Record<string, string> = {}
    for (const k of Object.keys(LABELS)) {
      if (k in values) known[k] = values[k]
    }
    await updateSettings(known)
    ElMessage.success('已保存')
    msg.value = '已保存（票据 TTL 在 60 秒内生效；其余项见上方标注）'
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    saving.value = false
  }
}
</script>

<style scoped lang="scss">
.page-alert {
  margin-bottom: 16px;
}

.settings-form {
  max-width: 760px;
}

.save-msg {
  margin-top: 16px;
}
</style>
