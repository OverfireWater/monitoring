<template>
  <el-card shadow="never">
    <template #header>设备</template>
    <el-alert v-if="err" :title="err" type="error" :closable="false" class="page-alert"></el-alert>
    <el-alert title="说明：停用后设备对客户端隐藏且无法取流；云台开关只控制客户端能否使用云台；品牌为设备接入的协议/厂商（cloudbirds 即千鸟物联）。"
              type="info" :closable="false" class="page-alert"></el-alert>
    <el-table v-loading="loading" :data="items" stripe>
      <el-table-column prop="id" label="ID" width="90"></el-table-column>
      <el-table-column label="品牌" width="130">
        <template #default="{ row }">
          <el-tooltip :content="`接入品牌 / 协议：${row.brand}`" placement="top">
            <span>{{ row.brand === 'cloudbirds' ? '千鸟物联' : row.brand || '—' }}</span>
          </el-tooltip>
        </template>
      </el-table-column>
      <el-table-column label="别名" min-width="260">
        <template #default="{ row }">
          <div v-if="editing === row.id" class="alias-edit">
            <el-input v-model="alias" maxlength="64" size="small"></el-input>
            <el-button type="primary" size="small" @click="saveAlias(row.id)">保存</el-button>
            <el-button size="small" @click="editing = null">取消</el-button>
          </div>
          <template v-else>
            <span>{{ row.alias || '（未命名）' }}</span>
            <el-button link type="primary" @click="startEdit(row)">改别名</el-button>
          </template>
        </template>
      </el-table-column>
      <el-table-column prop="serial" label="序列号" min-width="150"></el-table-column>
      <el-table-column label="支持能力" min-width="230">
        <template #default="{ row }">
          <el-tag v-for="name in row.capabilityNames ?? []" :key="name" size="small" class="cap-tag">{{ name }}</el-tag>
          <span v-if="(row.capabilityNames ?? []).length === 0">—</span>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="150">
        <template #default="{ row }">
          <span>{{ row.status === 1 ? '启用' : '禁用' }}</span>
          <el-button link type="primary" @click="toggleStatus(row)">{{ row.status === 1 ? '禁用' : '启用' }}</el-button>
        </template>
      </el-table-column>
      <el-table-column label="云台控制" width="120">
        <template #default="{ row }">
          <el-switch :model-value="row.ptzEnabled" inline-prompt active-text="开" inactive-text="关"
                     @change="(val) => togglePtz(row, val)"></el-switch>
        </template>
      </el-table-column>
      <el-table-column label="最后在线" min-width="220">
        <template #default="{ row }">{{ row.lastSeenAt ?? '—' }}</template>
      </el-table-column>
      <template #empty>
        <el-empty description="暂无设备（先在品牌账号同步设备）"></el-empty>
      </template>
    </el-table>
  </el-card>
</template>

<script setup lang="ts">
import {onMounted, ref} from "vue";
import {ElMessage} from "element-plus";
import {listDevices, patchDevice, type DeviceItem, type DevicePatchRequest} from "@/api/admin/devices";
import {errorMessage} from "@/utils/request";
import {confirmAction} from "@/utils/confirm";

const loading = ref(false)
const err = ref('')
const items = ref<DeviceItem[]>([])
const editing = ref<number | null>(null)
const alias = ref('')

const load = async () => {
  loading.value = true
  err.value = ''
  try {
    const res = await listDevices({size: 100})
    items.value = res.items ?? []
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)

const startEdit = (row: DeviceItem) => {
  editing.value = row.id
  alias.value = row.alias
}

const patch = async (id: number, body: DevicePatchRequest) => {
  err.value = ''
  try {
    await patchDevice(id, body)
    editing.value = null
    ElMessage.success('已保存')
    await load()
  } catch (e) {
    err.value = errorMessage(e)
  }
}

const saveAlias = async (id: number) => {
  if (!(await confirmAction('确认提交设备修改？'))) return
  await patch(id, {alias: alias.value})
}

const toggleStatus = async (row: DeviceItem) => {
  const disabling = row.status === 1
  const text = disabling
    ? '停用后该设备会从所有客户端列表隐藏，实时/回放/云台请求都会被拒绝；数据不会删除，可重新启用。'
    : '确认重新启用该设备？启用后客户端可见，并可继续取流。'
  if (!(await confirmAction(text))) return
  await patch(row.id, {status: disabling ? 0 : 1})
}

const togglePtz = async (row: DeviceItem, value: unknown) => {
  if (typeof value !== 'boolean') return
  const text = value
    ? '确认允许客户端使用该设备的云台控制？'
    : '关闭后所有客户端都无法控制该设备云台；设备本身能力不变。确认关闭？'
  if (!(await confirmAction(text))) return
  await patch(row.id, {ptzEnabled: value})
}
</script>

<style scoped lang="scss">
.page-alert {
  margin-bottom: 16px;
}

.alias-edit {
  display: flex;
  align-items: center;
  gap: 8px;
}

.cap-tag {
  margin: 0 4px 4px 0;
}
</style>
