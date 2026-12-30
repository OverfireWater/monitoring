<template>
  <el-card shadow="never">
    <template #header>客户端准入</template>
    <el-tabs v-model="filter" class="status-tabs" @tab-change="load">
      <el-tab-pane v-for="t in TABS" :key="t.value" :name="t.value">
        <template #label>
          {{ t.label }}
          <span class="tab-count">{{ counts[t.value] ?? '—' }}</span>
        </template>
      </el-tab-pane>
    </el-tabs>
    <p class="hint">放行 = 允许客户端进入系统，并自动拥有全部现有及后续新增设备；设备授权仅用于单独撤销或恢复。</p>
    <el-alert v-if="err" :title="err" type="error" :closable="false" class="page-alert"></el-alert>
    <el-table v-loading="loading" :data="items" stripe>
      <el-table-column prop="id" label="ID" width="80"></el-table-column>
      <el-table-column label="设备编号" width="120">
        <template #default="{ row }">
          <el-tooltip :content="`与 App「我的」页设备编号一致（原始值 ${row.clientNo}）`" placement="top">
            <span>{{ formatClientNo(row.clientNo) }}</span>
          </el-tooltip>
        </template>
      </el-table-column>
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
      <el-table-column label="操作" width="250" fixed="right">
        <template #default="{ row }">
          <div class="actions">
            <el-button v-if="row.status === 0" type="primary" size="small" @click="approve(row.id)">放行</el-button>
            <el-button size="small" @click="openDevices(row)">设备授权</el-button>
            <el-dropdown trigger="click" @command="onCommand($event, row)">
              <el-button size="small">
                更多
                <el-icon class="el-icon--right"><ArrowDown/></el-icon>
              </el-button>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item v-if="row.status !== 2" command="disable">禁用</el-dropdown-item>
                  <el-dropdown-item v-if="row.status !== 0" command="reset">解绑</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </div>
        </template>
      </el-table-column>
      <template #empty>
        <el-empty description="暂无客户端"></el-empty>
      </template>
    </el-table>
  </el-card>

  <el-dialog v-model="deviceDialog"
             :title="`设备授权 · 设备编号 ${formatClientNo(deviceClient?.clientNo ?? '—')}`" width="760px">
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
      <el-table-column label="操作" width="100" fixed="right">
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
import {onMounted, ref} from "vue";
import {ElMessage, ElMessageBox} from "element-plus";
import {ArrowDown} from "@element-plus/icons-vue";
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
import {formatClientNo} from "@/utils/auditDisplay";

const STATUS: Record<number, string> = {0: '待审核', 1: '已放行', 2: '已禁用'}
const TABS = [
  {label: '待审核', value: '0'},
  {label: '已放行', value: '1'},
  {label: '已禁用', value: '2'},
  {label: '全部', value: ''},
]

const loading = ref(false)
const err = ref('')
const items = ref<ClientItem[]>([])
// 与旧版一致：默认查看待审核
const filter = ref<string>('0')
const counts = ref<Record<string, number>>({})
const deviceDialog = ref(false)
const deviceClient = ref<ClientItem | null>(null)
const deviceItems = ref<ClientDeviceAccessItem[]>([])
const deviceLoading = ref(false)
const deviceErr = ref('')

const loadCounts = async () => {
  try {
    const [pending, approved, disabled] = await Promise.all([0, 1, 2].map((status) => listClients({size: 1, status})))
    counts.value = {
      '0': pending.total,
      '1': approved.total,
      '2': disabled.total,
      '': pending.total + approved.total + disabled.total,
    }
  } catch {
    // 计数失败不影响列表
  }
}

const load = async () => {
  loading.value = true
  err.value = ''
  void loadCounts()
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
  let reason: string
  try {
    const res = await ElMessageBox.prompt('请输入禁用原因（必填）', '禁用客户端', {
      confirmButtonText: '禁用',
      cancelButtonText: '取消',
      inputPlaceholder: '禁用原因（必填）',
      inputValidator: (v: string) => (v && v.trim() ? true : '禁用必须填写原因'),
    })
    reason = res.value.trim()
  } catch {
    return
  }
  err.value = ''
  try {
    await disableClient(id, reason)
    ElMessage.success('操作成功')
    await load()
  } catch (e) {
    err.value = errorMessage(e)
  }
}

const onCommand = (cmd: unknown, row: ClientItem) => {
  if (cmd === 'disable') void disable(row.id)
  else if (cmd === 'reset') void reset(row.id)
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
.status-tabs {
  margin-bottom: 8px;
}

.hint {
  margin: 0 0 12px;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.status-tabs :deep(.el-tabs__content) {
  display: none;
}

.tab-count {
  display: inline-block;
  min-width: 18px;
  height: 18px;
  line-height: 18px;
  margin-left: 6px;
  padding: 0 6px;
  border-radius: 9px;
  background: var(--el-fill-color);
  color: var(--el-text-color-secondary);
  font-size: 12px;
  font-weight: 500;
  text-align: center;
}

.status-tabs :deep(.el-tabs__item.is-active .tab-count) {
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
}

.page-alert {
  margin-bottom: 16px;
}

.actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>
