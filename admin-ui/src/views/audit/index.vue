<template>
  <el-card shadow="never">
    <template #header>审计（只读）</template>
    <el-form :inline="true" :model="filters" class="filter-form" @submit.prevent>
      <el-form-item label="动作">
        <el-select v-model="filters.action" placeholder="全部动作" clearable filterable style="width: 220px">
          <el-option v-for="o in AUDIT_ACTION_OPTIONS" :key="o.value" :label="o.label" :value="o.value"></el-option>
        </el-select>
      </el-form-item>
      <el-form-item label="目标类型">
        <el-select v-model="filters.targetType" placeholder="全部类型" clearable style="width: 160px">
          <el-option v-for="o in AUDIT_TARGET_TYPE_OPTIONS" :key="o.value" :label="o.label" :value="o.value"></el-option>
        </el-select>
      </el-form-item>
      <el-form-item label="起">
        <el-date-picker v-model="filters.from" type="date" value-format="YYYY-MM-DD" placeholder="开始日期"></el-date-picker>
      </el-form-item>
      <el-form-item label="止">
        <el-date-picker v-model="filters.to" type="date" value-format="YYYY-MM-DD" placeholder="结束日期"></el-date-picker>
      </el-form-item>
      <el-form-item>
        <el-button type="primary" @click="load">查询</el-button>
      </el-form-item>
    </el-form>
    <el-alert v-if="err" :title="err" type="error" :closable="false" class="page-alert"></el-alert>
    <p class="hint">共 {{ total }} 条。审计记录不可编辑或删除。</p>
    <el-table v-loading="loading" :data="items" stripe>
      <el-table-column prop="createdAt" label="时间" min-width="210"></el-table-column>
      <el-table-column label="主体" min-width="140">
        <template #default="{ row }">
          {{ ACTORS[row.actorType] ?? row.actorType }}{{ row.actorId ? `#${row.actorId}` : '' }}
        </template>
      </el-table-column>
      <el-table-column label="动作" min-width="200">
        <template #default="{ row }">
          <el-tooltip :content="row.action" placement="top">
            <span>{{ formatAuditAction(row.action) }}</span>
          </el-tooltip>
        </template>
      </el-table-column>
      <el-table-column label="目标" min-width="150">
        <template #default="{ row }">
          {{ formatAuditTarget(row.targetType, row.targetId) }}
        </template>
      </el-table-column>
      <el-table-column label="结果" width="100">
        <template #default="{ row }">
          <el-tag :type="row.result === 1 ? 'success' : 'danger'">{{ row.result === 1 ? '成功' : '失败' }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="IP" min-width="130">
        <template #default="{ row }">{{ row.ip || '—' }}</template>
      </el-table-column>
      <template #empty>
        <el-empty description="暂无记录"></el-empty>
      </template>
    </el-table>
  </el-card>
</template>

<script setup lang="ts">
import {onMounted, reactive, ref} from "vue";
import {listAudits, type AuditItem} from "@/api/admin/audit";
import {errorMessage} from "@/utils/request";
import {
  AUDIT_ACTION_OPTIONS,
  AUDIT_TARGET_TYPE_OPTIONS,
  formatAuditAction,
  formatAuditTarget
} from "@/utils/auditDisplay";

const ACTORS: Record<number, string> = {1: '管理员', 2: '客户端', 3: '系统'}

const loading = ref(false)
const err = ref('')
const items = ref<AuditItem[]>([])
const total = ref(0)
const filters = reactive({
  action: '',
  targetType: '',
  from: '',
  to: ''
})

const load = async () => {
  loading.value = true
  err.value = ''
  try {
    const res = await listAudits({
      size: 50,
      action: filters.action.trim() || undefined,
      targetType: filters.targetType.trim() || undefined,
      from: filters.from || undefined,
      to: filters.to || undefined
    })
    items.value = res.items ?? []
    total.value = res.total ?? 0
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<style scoped lang="scss">
.filter-form {
  margin-bottom: 8px;
}

.page-alert {
  margin-bottom: 16px;
}

.hint {
  margin: 0 0 12px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
</style>
