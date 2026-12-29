<template>
  <el-card shadow="never">
    <template #header>客户端准入</template>
    <div class="toolbar">
      <span class="toolbar-label">状态</span>
      <el-select v-model="filter" style="width: 160px" @change="load">
        <el-option label="全部" value=""></el-option>
        <el-option label="待审核" value="0"></el-option>
        <el-option label="已放行" value="1"></el-option>
        <el-option label="已禁用" value="2"></el-option>
      </el-select>
    </div>
    <el-alert v-if="err" :title="err" type="error" :closable="false" class="page-alert"></el-alert>
    <el-table v-loading="loading" :data="items" stripe>
      <el-table-column prop="id" label="ID" width="80"></el-table-column>
      <el-table-column prop="fpShort" label="编号" width="120"></el-table-column>
      <el-table-column label="型号" min-width="110">
        <template #default="{ row }">{{ row.model || '—' }}</template>
      </el-table-column>
      <el-table-column label="掩码 MAC" min-width="130">
        <template #default="{ row }">{{ row.macMasked || '—' }}</template>
      </el-table-column>
      <el-table-column label="状态" min-width="170">
        <template #default="{ row }">
          <span>{{ STATUS[row.status] ?? row.status }}</span>
          <span v-if="row.status === 2 && row.disabledReason">（{{ row.disabledReason }}）</span>
        </template>
      </el-table-column>
      <el-table-column prop="createdAt" label="提交时间" min-width="210"></el-table-column>
      <el-table-column label="操作" min-width="460">
        <template #default="{ row }">
          <div class="actions">
            <el-button v-if="row.status === 0" type="primary" size="small" @click="approve(row.id)">放行</el-button>
            <template v-if="row.status !== 2">
              <el-input v-model="reasons[row.id]" placeholder="禁用原因（必填）" maxlength="255" size="small"
                        class="reason-input"></el-input>
              <el-button size="small" @click="disable(row.id)">禁用</el-button>
            </template>
            <el-button v-if="row.status !== 0" size="small" @click="reset(row.id)">解绑</el-button>
            <el-button size="small" @click="openDevices(row)">设备授权</el-button>
          </div>
        </template>
      </el-table-column>
      <template #empty>
        <el-empty description="暂无客户端"></el-empty>
      </template>
    </el-table>
  </el-card>

  <el-dialog v-model="deviceDialog" :title="`设备授权 · 客户端 #${deviceClient?.id ?? ''}`" width="760px">
    <el-alert v-if="deviceErr" :title="deviceErr" type="error" :closable="false" class="page-alert"></el-alert>
    <el-table v-loading="deviceLoading" :data="deviceItems" stripe>
      <el-table-column prop="deviceId" label="设备 ID" width="90"></el-table-column>
      <el-table-column label="别名" min-width="150">
        <template #default="{ row }">{{ row.alias || '（未命名）' }}</template>
      </el-table-column>
      <el-table-column label="设备状态" width="100">
        <template #default="{ row }">{{ row.status === 1 ? '启用' : '禁用' }}</template>
      </el-table-column>
      <el-table-column label="授权状态" width="100">
        <template #default="{ row }">
          <el-tag :type="row.authorized ? 'success' : 'info'">
            {{ row.authorized ? '已授权' : '未授权' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="授权时间" min-width="170">
        <template #default="{ row }">{{ row.grantedAt ?? '—' }}</template>
      </el-table-column>
      <el-table-column label="操作" width="100">
        <template #default="{ row }">
          <el-button v-if="row.authorized" size="small" type="danger" @click="revokeDevice(row)">撤销</el-button>
          <el-button v-else size="small" type="primary" @click="authorizeDevice(row)">授权</el-button>
        </template>
      </el-table-column>
      <template #empty>
        <el-empty description="暂无设备"></el-empty>
      </template>
    </el-table>
  </el-dialog>
</template>

<script setup lang="ts">
import {onMounted, reactive, ref} from "vue";
import {ElMessage} from "element-plus";
import {
  approveClient,
  authorizeClientDevice,
  disableClient,
  listClientDevices,
  listClients,
  resetClient,
  revokeClientDevice,
  type ClientDeviceAccessItem,
  type ClientItem
} from "@/api/admin/clients";
import {errorMessage} from "@/utils/request";
import {confirmAction} from "@/utils/confirm";

const STATUS: Record<number, string> = {0: '待审核', 1: '已放行', 2: '已禁用'}

const loading = ref(false)
const err = ref('')
const items = ref<ClientItem[]>([])
// 与旧版一致：默认查看待审核
const filter = ref<string>('0')
const reasons = reactive<Record<number, string>>({})
const deviceDialog = ref(false)
const deviceClient = ref<ClientItem | null>(null)
const deviceItems = ref<ClientDeviceAccessItem[]>([])
const deviceLoading = ref(false)
const deviceErr = ref('')

const load = async () => {
  loading.value = true
  err.value = ''
  try {
    const res = await listClients({
      size: 100,
      status: filter.value === '' ? undefined : Number(filter.value)
    })
    items.value = res.items ?? []
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)

const act = async (action: () => Promise<unknown>) => {
  if (!(await confirmAction('确认执行该操作？'))) return
  err.value = ''
  try {
    await action()
    ElMessage.success('操作成功')
    await load()
  } catch (e) {
    err.value = errorMessage(e)
  }
}

const approve = (id: number) => act(() => approveClient(id))

const disable = async (id: number) => {
  const reason = (reasons[id] ?? '').trim()
  if (!reason) {
    err.value = '禁用必须填写原因'
    return
  }
  await act(() => disableClient(id, reason))
}

const reset = (id: number) => act(() => resetClient(id))

const loadDevices = async () => {
  if (!deviceClient.value) return
  deviceLoading.value = true
  deviceErr.value = ''
  try {
    const res = await listClientDevices(deviceClient.value.id)
    deviceItems.value = res.items ?? []
  } catch (e) {
    deviceErr.value = errorMessage(e)
  } finally {
    deviceLoading.value = false
  }
}

const openDevices = (row: ClientItem) => {
  deviceClient.value = row
  deviceItems.value = []
  deviceDialog.value = true
  void loadDevices()
}

const authorizeDevice = async (row: ClientDeviceAccessItem) => {
  if (!deviceClient.value) return
  if (!(await confirmAction(`确认授权该客户端访问设备 #${row.deviceId}？`))) return
  deviceErr.value = ''
  try {
    await authorizeClientDevice(deviceClient.value.id, row.deviceId)
    ElMessage.success('授权成功')
    await loadDevices()
  } catch (e) {
    deviceErr.value = errorMessage(e)
  }
}

const revokeDevice = async (row: ClientDeviceAccessItem) => {
  if (!deviceClient.value) return
  if (!(await confirmAction(`确认撤销该客户端对设备 #${row.deviceId} 的授权？`))) return
  deviceErr.value = ''
  try {
    await revokeClientDevice(deviceClient.value.id, row.deviceId)
    ElMessage.success('撤销成功')
    await loadDevices()
  } catch (e) {
    deviceErr.value = errorMessage(e)
  }
}
</script>

<style scoped lang="scss">
.toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 16px;
}

.toolbar-label {
  color: var(--el-text-color-regular);
  font-size: 14px;
}

.page-alert {
  margin-bottom: 16px;
}

.actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.reason-input {
  width: 180px;
}
</style>
