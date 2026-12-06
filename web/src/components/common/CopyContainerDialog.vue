<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { fetchResources } from '@/api/resource'
import { listPresetResources } from '@/api/preset'
import type { Resource, ResourceType } from '@/types/resource'

const props = defineProps<{
  modelValue: boolean
  source: { id: string; name: string; type?: ResourceType } | null
  copy: (data: { name: string; resource_ids: string[] }) => Promise<unknown>
}>()
const emit = defineEmits<{ (event: 'update:modelValue', value: boolean): void }>()
const name = ref('')
const resources = ref<Resource[]>([])
const selected = ref<string[]>([])
const loading = ref(false)
const failed = ref(false)
const submitting = ref(false)
const completed = ref(false)
let version = 0
const labels: Record<ResourceType, string> = { skill: 'Skill', mdconfig: 'MdConfig', config: 'Config', prompt: 'Prompt' }
const columns = computed(() => (['skill', 'mdconfig', 'config', 'prompt'] as ResourceType[])
  .map(type => ({ type, label: labels[type], resources: resources.value.filter(r => r.type === type) }))
  .filter(column => column.resources.length > 0))
function count(ids: Resource[]) { return ids.filter(r => selected.value.includes(r.id)).length }
function toggleAll(ids: Resource[], checked: unknown) {
  const other = selected.value.filter(id => !ids.some(r => r.id === id))
  selected.value = checked ? [...other, ...ids.map(r => r.id)] : other
}
watch(() => [props.modelValue, props.source] as const, async () => {
  const token = ++version
  if (!props.modelValue || !props.source) return
  const source = props.source
  name.value = source.name + '-copy'
  resources.value = []
  selected.value = []
  loading.value = true
  failed.value = false
  completed.value = false
  try {
    let list: Resource[] = []
    if (!source.type) {
      list = await listPresetResources(source.id)
    } else {
      for (let page = 1; ; page++) {
        const result = await fetchResources({ type: source.type, group_id: source.id, page, page_size: 100 })
        if (token !== version) return
        list.push(...result.list)
        if (list.length >= result.total) break
        if (!result.list.length) throw new Error('来源资源列表已改变，请重新打开')
      }
    }
    if (token !== version) return
    resources.value = list
    selected.value = list.map(r => r.id)
  } catch (error: any) {
    if (token !== version) return
    failed.value = true
    ElMessage.error(error?.message || '加载资源失败')
  } finally {
    if (token === version) loading.value = false
  }
}, { immediate: true })
async function confirmCopy() {
  if (submitting.value || completed.value || !props.modelValue || loading.value || failed.value || !name.value.trim()) return
  const token = version
  submitting.value = true
  try {
    await props.copy({ name: name.value.trim(), resource_ids: [...selected.value] })
    if (token === version) {
      completed.value = true
      emit('update:modelValue', false)
    }
  } catch (error: any) {
    ElMessage.error(error?.message || '复制失败')
  } finally { submitting.value = false }
}
</script>

<template>
  <el-dialog :model-value="modelValue" title="复制" :width="source?.type ? '460px' : 'min(1100px, 92vw)'"
    :close-on-click-modal="!submitting" :close-on-press-escape="!submitting" :show-close="!submitting"
    @update:model-value="emit('update:modelValue', $event)">
    <el-form label-position="top" @submit.prevent="confirmCopy">
      <el-form-item label="名称"><el-input v-model="name" :disabled="submitting" placeholder="输入副本名称" /></el-form-item>
      <div v-if="loading" role="status">加载资源中...</div>
      <el-alert v-else-if="failed" title="加载失败，请关闭后重试" type="error" :closable="false" />
      <div v-else-if="!resources.length" class="text-gray-500">来源没有资源，将复制为空{{ source?.type ? '分组' : ' Preset' }}。</div>
      <div v-else class="flex gap-4 overflow-x-auto">
        <section v-for="column in columns" :key="column.type" class="flex-1 min-w-[180px]">
          <el-checkbox :model-value="count(column.resources) === column.resources.length"
            :indeterminate="count(column.resources) > 0 && count(column.resources) < column.resources.length"
            :disabled="submitting" @change="toggleAll(column.resources, $event)">
            {{ column.label }} 全选 ({{ count(column.resources) }}/{{ column.resources.length }})
          </el-checkbox>
          <el-checkbox-group v-model="selected" :disabled="submitting" class="flex flex-col max-h-80 overflow-y-auto">
            <el-checkbox v-for="resource in column.resources" :key="resource.id" :value="resource.id" class="!ml-0 !mr-0">
              <span :title="resource.name">{{ resource.name }}</span>
            </el-checkbox>
          </el-checkbox-group>
        </section>
      </div>
    </el-form>
    <template #footer>
      <el-button :disabled="submitting" @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="submitting" :disabled="completed || loading || failed || !name.trim()" @click="confirmCopy">复制</el-button>
    </template>
  </el-dialog>
</template>
