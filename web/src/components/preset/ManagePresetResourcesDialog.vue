<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { deletePrivateResource, unlinkResources } from '@/api/preset'
import type { PresetResource } from '@/types/preset'

const props = defineProps<{
  visible: boolean
  presetId: string
  label: string
  resources: PresetResource[]
}>()
const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'success', presetId: string): void
  (e: 'edit', resource: PresetResource): void
  (e: 'editContent', resource: PresetResource): void
  (e: 'viewContent', resource: PresetResource): void
}>()

const candidates = ref<PresetResource[]>([])
const selectedIds = ref<string[]>([])
const errors = ref<Record<string, string>>({})
const batchPresetId = ref('')
const batchLabel = ref('')
const confirmationVisible = ref(false)
const pending = ref<PresetResource[]>([])
const processing = ref(false)
const allSelected = computed(() => candidates.value.length > 0 && selectedIds.value.length === candidates.value.length)
const indeterminate = computed(() => selectedIds.value.length > 0 && !allSelected.value)
const privateCount = computed(() => pending.value.filter((r) => !!r.owner_preset_id).length)

function openManagement() {
  if (processing.value) return
  batchPresetId.value = props.presetId
  batchLabel.value = props.label
  candidates.value = props.resources.map((r) => ({ ...r }))
  selectedIds.value = []
  errors.value = {}
  pending.value = []
  confirmationVisible.value = false
}
watch(() => props.visible, (visible) => { if (visible) openManagement() })
watch(() => props.presetId, () => { if (!processing.value) closeManagement() })

function closeManagement() {
  if (processing.value) return
  confirmationVisible.value = false
  emit('update:visible', false)
}
function toggleAll(checked: boolean | string | number) {
  if (!processing.value) selectedIds.value = checked ? candidates.value.map((r) => r.id) : []
}
function requestRemoval() {
  if (processing.value || confirmationVisible.value || !props.visible) return
  const ids = new Set(selectedIds.value)
  pending.value = candidates.value.filter((r) => ids.has(r.id))
  if (pending.value.length > 0) confirmationVisible.value = true
}
function cancelConfirmation() {
  if (!processing.value) confirmationVisible.value = false
}
function editResource(resource: PresetResource, content: boolean) {
  if (processing.value) return
  closeManagement()
  if (!resource.owner_preset_id) emit('viewContent', resource)
  else if (content) emit('editContent', resource)
  else emit('edit', resource)
}
async function confirmRemoval() {
  if (processing.value || !confirmationVisible.value || pending.value.length === 0) return
  processing.value = true
  errors.value = {}
  const presetId = batchPresetId.value
  const resources = [...pending.value]
  const succeeded = new Set<string>()
  try {
    for (const resource of resources.filter((r) => !!r.owner_preset_id)) {
      try {
        await deletePrivateResource(presetId, resource.id)
        succeeded.add(resource.id)
      } catch (e: any) {
        errors.value[resource.id] = e?.message || '删除失败，请重试'
      }
    }
    const linked = resources.filter((r) => !r.owner_preset_id)
    if (linked.length > 0) {
      try {
        await unlinkResources(presetId, linked.map((r) => r.id))
        for (const resource of linked) succeeded.add(resource.id)
      } catch (e: any) {
        for (const resource of linked) errors.value[resource.id] = e?.message || '取消关联失败，请重试'
      }
    }
    candidates.value = candidates.value.filter((r) => !succeeded.has(r.id))
    selectedIds.value = selectedIds.value.filter((id) => !succeeded.has(id))
    pending.value = []
    confirmationVisible.value = false
    if (succeeded.size > 0) emit('success', presetId)
    const failed = resources.length - succeeded.size
    if (failed > 0) ElMessage.warning(`已完成 ${succeeded.size} 项，${failed} 项失败，请查看列表后重试`)
    else ElMessage.success(`已完成 ${succeeded.size} 项`)
  } finally {
    processing.value = false
    if (props.presetId !== presetId || candidates.value.length === 0) closeManagement()
  }
}
</script>

<template>
  <el-dialog
    :model-value="visible"
    :title="`管理 ${batchLabel}`"
    width="680px"
    class="preset-resource-management preset-resource-management-theme"
    :style="{ maxWidth: 'calc(100vw - 32px)' }"
    :close-on-click-modal="false"
    :close-on-press-escape="!processing && !confirmationVisible"
    :show-close="!processing && !confirmationVisible"
    @update:model-value="closeManagement"
  >
    <p class="text-sm text-gray-600 dark:text-gray-300 mb-3">
      私有资源将永久删除；关联资源仅从当前 Preset 移除。
    </p>
    <div class="flex items-center justify-between mb-2">
      <el-checkbox :model-value="allSelected" :indeterminate="indeterminate" :disabled="processing || confirmationVisible" @change="toggleAll">全选</el-checkbox>
      <span class="text-xs text-gray-500 dark:text-gray-400">已选 {{ selectedIds.length }} / {{ candidates.length }}</span>
    </div>
    <div class="max-h-[50vh] overflow-y-auto border border-gray-200 dark:border-gray-700 rounded p-3">
      <el-checkbox-group v-model="selectedIds" :disabled="processing || confirmationVisible" aria-label="Preset 待管理资源">
        <div v-for="resource in candidates" :key="resource.id" class="py-2 border-b last:border-b-0 border-gray-100 dark:border-gray-700">
          <div class="flex items-start gap-3">
            <el-checkbox :label="resource.id" class="flex-1 min-w-0 management-resource-checkbox">
              <span
                class="text-[10px] px-1.5 py-0.5 rounded-full font-medium"
                :class="resource.owner_preset_id
                  ? 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
                  : 'bg-orange-100 text-orange-700 dark:bg-orange-900/40 dark:text-orange-300'"
              >{{ resource.owner_preset_id ? '私有' : '关联' }}</span>
              <span class="ml-2 whitespace-normal break-all text-gray-800 dark:text-gray-100">{{ resource.name }}</span>
              <span class="block text-xs text-gray-500 dark:text-gray-400">{{ resource.owner_preset_id ? '永久删除并撤销相关部署' : '仅取消当前 Preset 关联' }}</span>
            </el-checkbox>
            <div class="flex gap-1 flex-shrink-0">
              <el-button v-if="resource.owner_preset_id" text size="small" :disabled="processing || confirmationVisible" @click="editResource(resource, false)">编辑</el-button>
              <el-button text size="small" :disabled="processing || confirmationVisible" @click="editResource(resource, true)">{{ resource.owner_preset_id ? '编辑内容' : '查看内容' }}</el-button>
            </div>
          </div>
          <p v-if="errors[resource.id]" class="text-xs text-red-600 dark:text-red-400 mt-1" role="alert">{{ errors[resource.id] }}</p>
        </div>
      </el-checkbox-group>
      <div v-if="candidates.length === 0" class="text-sm text-gray-400 py-4 text-center">没有可管理的资源</div>
    </div>
    <template #footer>
      <el-button :disabled="processing || confirmationVisible" @click="closeManagement">关闭</el-button>
      <el-button type="danger" :disabled="selectedIds.length === 0 || processing || confirmationVisible" @click="requestRemoval">移除所选（{{ selectedIds.length }}）</el-button>
    </template>
  </el-dialog>

  <el-dialog
    :model-value="confirmationVisible"
    title="确认移除所选资源"
    width="560px"
    class="preset-resource-management-theme"
    :style="{ maxWidth: 'calc(100vw - 32px)' }"
    :close-on-click-modal="false"
    :close-on-press-escape="!processing"
    :show-close="!processing"
    @update:model-value="cancelConfirmation"
  >
    <p class="text-sm text-gray-700 dark:text-gray-200 mb-2">将永久删除 {{ privateCount }} 个私有资源，取消 {{ pending.length - privateCount }} 个资源关联。</p>
    <p class="text-xs text-gray-500 dark:text-gray-400 mb-3">私有资源会撤销所有相关部署，此操作不可恢复。关联资源保留源资源及其他 Preset 关联，当前 Preset 的跟踪部署会同步移除，静态部署保留。清理失败时可能已有部分目标完成清理，失败项可重试。</p>
    <ul class="max-h-[40vh] overflow-y-auto list-disc pl-5 space-y-2 text-sm" aria-label="待移除资源名单">
      <li v-for="resource in pending" :key="resource.id" class="break-all">{{ resource.name }} — {{ resource.owner_preset_id ? '删除私有资源' : '取消关联' }}</li>
    </ul>
    <template #footer>
      <el-button :disabled="processing" @click="cancelConfirmation">取消</el-button>
      <el-button type="danger" :loading="processing" @click="confirmRemoval">确定移除</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
/* 与私有资源复制弹窗一致，仅补齐这两层弹窗的暗色主题变量。 */
:global(.dark .preset-resource-management-theme) {
  --el-dialog-bg-color: #1f2937;
  --el-bg-color: #1f2937;
  --el-fill-color-blank: #111827;
  --el-text-color-primary: #f3f4f6;
  --el-text-color-regular: #d1d5db;
  --el-text-color-secondary: #cbd5e1;
  --el-text-color-placeholder: #9ca3af;
  --el-border-color: #6b7280;
  --el-border-color-light: #4b5563;
  --el-disabled-bg-color: #374151;
  --el-disabled-border-color: #9ca3af;
  background-color: #1f2937;
  color: #f3f4f6;
}
.management-resource-checkbox {
  height: auto;
  align-items: flex-start;
  margin-right: 0;
}
.management-resource-checkbox :deep(.el-checkbox__input) {
  margin-top: 4px;
}
.management-resource-checkbox :deep(.el-checkbox__label) {
  min-width: 0;
  white-space: normal;
  line-height: 1.5;
}
</style>
