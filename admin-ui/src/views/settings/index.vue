<template>
  <el-card shadow="never">
    <template #header>设置</template>
    <el-alert v-if="err" :title="err" type="error" :closable="false" class="page-alert"></el-alert>
    <el-alert v-if="unrecognized > 0" :title="`另有 ${unrecognized} 个未识别设置项未展示`" type="warning"
              :closable="false" class="page-alert"></el-alert>
    <el-form v-loading="loading" label-position="top" class="settings-form">
      <template v-for="group in GROUPS" :key="group">
        <h3 class="group-title">{{ group }}</h3>
        <el-form-item v-for="d in defsOf(group)" :key="d.key" :label="d.label">
          <div class="field-line">
            <el-select v-if="d.kind === 'select'" v-model="values[d.key]" :disabled="d.readonly" style="width: 220px">
              <el-option v-for="o in d.options ?? []" :key="o.value" :label="o.label" :value="o.value"></el-option>
            </el-select>
            <el-input v-else-if="d.kind === 'text'" v-model="values[d.key]" :disabled="d.readonly" style="width: 220px"></el-input>
            <el-input-number v-else v-model="values[d.key]" :min="d.min" :max="d.max" :disabled="d.readonly"
                             controls-position="right" style="width: 180px"></el-input-number>
            <span v-if="d.unit" class="unit">{{ d.unit }}</span>
            <el-tag v-if="d.readonly" type="info" size="small" effect="plain">只读</el-tag>
          </div>
          <div class="field-desc">{{ d.desc }}</div>
        </el-form-item>
      </template>
    </el-form>
    <el-button type="primary" :loading="saving" :disabled="loading" @click="save">保存</el-button>
    <el-alert v-if="msg" :title="msg" type="success" :closable="false" class="save-msg"></el-alert>
  </el-card>
</template>

<script setup lang="ts">
import {onMounted, reactive, ref} from "vue";
import {ElMessage} from "element-plus";
import {getSettings, updateSettings} from "@/api/admin/settings";
import {errorMessage} from "@/utils/request";
import {confirmAction} from "@/utils/confirm";

type Option = { value: string; label: string }
type Def = {
  key: string
  group: string
  label: string
  kind: 'select' | 'number' | 'text'
  options?: Option[]
  min?: number
  max?: number
  unit?: string
  readonly?: boolean
  desc: string
}

const GROUPS = ['准入与票据', '安全与审计', '实时观看']
const DEFS: Def[] = [
  {
    key: 'client.enroll.mode', group: '准入与票据', label: '准入模式', kind: 'select', readonly: true,
    options: [{value: 'review', label: '人工审核'}, {value: 'auto', label: '自动通过'}],
    desc: '当前后端固定人工审核，自动通过不会生效；此项仅保留记录。'
  },
  {
    key: 'client.ticket.ttl_seconds', group: '准入与票据', label: '票据有效期', kind: 'number',
    min: 60, max: 31536000, unit: '秒',
    desc: '默认 2592000 秒（30 天），范围 60 秒–365 天；保存后约 60 秒内生效，过期自动续期。'
  },
  {
    key: 'admin.login.rate_limit', group: '安全与审计', label: '登录限流', kind: 'text', readonly: true,
    desc: '格式为「次数/窗口秒」；当前固定 10 次/10 分钟，修改不会生效。'
  },
  {
    key: 'audit.retention_days', group: '安全与审计', label: '审计保留天数', kind: 'number', readonly: true,
    min: 7, max: 3650, unit: '天',
    desc: '仅记录参考值；实际清理请执行 go run ./cmd/audit-clean -days N（另需 -ip-days N）。'
  },
  {
    key: 'live.max_concurrent', group: '实时观看', label: '最大并发会话', kind: 'number',
    min: 1, max: 8, unit: '路',
    desc: '实时观看管线同时允许的会话数上限，范围 1–8。'
  },
  {
    key: 'live.default_profile', group: '实时观看', label: '默认清晰度', kind: 'select',
    options: [{value: 'sub', label: '子码流'}, {value: 'main', label: '主码流'}],
    desc: '实时观看默认使用的码流。'
  },
  {
    key: 'live.monthly_budget_gb', group: '实时观看', label: '月度流量预算', kind: 'number',
    min: 1, max: 100000, unit: 'GB',
    desc: '每自然月实时观看流量预算，超限后实时观看会被限流；范围 1–100000 GB。'
  },
  {
    key: 'live.session_max_minutes', group: '实时观看', label: '单次最长时长', kind: 'number',
    min: 1, max: 1440, unit: '分钟',
    desc: '单次实时观看的时长上限，范围 1–1440 分钟。'
  }
]
const DEF_MAP = new Map(DEFS.map((d) => [d.key, d]))

const defsOf = (group: string) => DEFS.filter((d) => d.group === group)

const loading = ref(false)
const saving = ref(false)
const err = ref('')
const msg = ref('')
const unrecognized = ref(0)
const values = reactive<Record<string, string | number>>({})

const load = async () => {
  loading.value = true
  err.value = ''
  msg.value = ''
  try {
    const d = await getSettings()
    for (const key of Object.keys(values)) delete values[key]
    unrecognized.value = 0
    for (const it of d.items ?? []) {
      const def = DEF_MAP.get(it.key)
      if (!def) {
        unrecognized.value++
        continue
      }
      values[it.key] = def.kind === 'number' ? Number(it.value) : it.value
    }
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
    const payload: Record<string, string> = {}
    for (const def of DEFS) {
      if (def.readonly || !(def.key in values)) continue
      payload[def.key] = String(values[def.key])
    }
    await updateSettings(payload)
    ElMessage.success('已保存')
    msg.value = '已保存（票据有效期约 60 秒内生效；只读项不会提交）'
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
  max-width: 860px;
}

.group-title {
  margin: 8px 0 14px;
  font-size: 15px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.group-title:not(:first-child) {
  margin-top: 24px;
}

.field-line {
  display: flex;
  align-items: center;
  gap: 8px;
}

.unit {
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

.field-desc {
  margin-top: 6px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
  line-height: 1.5;
  max-width: 760px;
}

.save-msg {
  margin-top: 16px;
}
</style>
