<template>
  <div class="overview-page" v-loading="loading">
    <el-alert v-if="err" :title="err" type="error" :closable="false" class="page-alert"></el-alert>
    <el-row :gutter="16" class="stat-row">
      <el-col :span="6">
        <el-card shadow="hover">
          <div class="stat-label">设备总数</div>
          <div class="stat-value">{{ data?.devicesTotal ?? 0 }}</div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card shadow="hover">
          <div class="stat-label">启用设备</div>
          <div class="stat-value">{{ data?.devicesEnabled ?? 0 }}</div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card shadow="hover">
          <div class="stat-label">待审客户端</div>
          <div class="stat-value">{{ data?.clientsPending ?? 0 }}</div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card shadow="hover">
          <div class="stat-label">客户端总数</div>
          <div class="stat-value">{{ data?.clientsTotal ?? 0 }}</div>
        </el-card>
      </el-col>
    </el-row>
    <el-card shadow="never">
      <template #header>最近审计 5 条</template>
      <el-table :data="data?.recentAudits ?? []" stripe>
        <el-table-column label="动作" min-width="200">
          <template #default="{ row }">
            <el-tooltip :content="row.action" placement="top">
              <span>{{ formatAuditAction(row.action) }}</span>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="目标" min-width="120">
          <template #default="{ row }">{{ formatAuditTarget(row.targetType, row.targetId) }}</template>
        </el-table-column>
        <el-table-column label="结果" width="100">
          <template #default="{ row }">
            <el-tag :type="row.result === 1 ? 'success' : 'danger'">{{ row.result === 1 ? '成功' : '失败' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="createdAt" label="时间" min-width="220"></el-table-column>
        <template #empty>
          <el-empty description="暂无记录"></el-empty>
        </template>
      </el-table>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import {onMounted, ref} from "vue";
import {getOverview, type OverviewResponse} from "@/api/admin/overview";
import {errorMessage} from "@/utils/request";
import {formatAuditAction, formatAuditTarget} from "@/utils/auditDisplay";

const loading = ref(false)
const err = ref('')
const data = ref<OverviewResponse | null>(null)

const load = async () => {
  loading.value = true
  err.value = ''
  try {
    data.value = await getOverview()
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<style scoped lang="scss">
.page-alert {
  margin-bottom: 16px;
}

.stat-row {
  margin-bottom: 16px;
}

.stat-label {
  color: var(--el-text-color-secondary);
  font-size: 13px;
  margin-bottom: 8px;
}

.stat-value {
  color: var(--el-text-color-primary);
  font-size: 26px;
  font-weight: 600;
  line-height: 1.2;
}
</style>
