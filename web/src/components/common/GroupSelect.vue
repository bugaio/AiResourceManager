<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useGroupStore } from '@/stores/group'
import type { ResourceType } from '@/types/resource'

/** 分组选择组件 - 带快速创建功能 */
const props = defineProps<{
  modelValue: string[]
  type: ResourceType
  drafts: { id: string; name: string }[]
  lockedGroupId: string
  allowedGroupIds?: string[]
  disabled?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: string[]): void
  (e: 'create', name: string): void
}>()

const groupStore = useGroupStore()
const groups = computed(() => [
  ...groupStore.groups.filter((group) => group.type === props.type && (props.allowedGroupIds === undefined || props.allowedGroupIds.includes(group.id))),
  ...props.drafts,
])

// 新建分组仅加入本次表单草稿。
const newGroupName = ref('')

onMounted(() => {
  // 确保分组数据已加载
  if (groupStore.groups.length === 0) {
    groupStore.fetchGroups()
  }
})

/** 切换分组选中状态 */
function toggleGroup(id: string) {
  if (props.disabled || id === props.lockedGroupId) return
  const current = [...props.modelValue]
  const idx = current.indexOf(id)
  if (idx === -1) {
    current.push(id)
  } else {
    current.splice(idx, 1)
  }
  emit('update:modelValue', current)
}

/** 快速创建分组草稿 */
function handleCreate() {
  const name = newGroupName.value.trim()
  if (!name || props.disabled) return
  const existing = groups.value.find((group) => group.name === name)
  if (existing) {
    if (!props.modelValue.includes(existing.id)) {
      emit('update:modelValue', [...props.modelValue, existing.id])
    }
  } else {
    emit('create', name)
  }
  newGroupName.value = ''
}
</script>

<template>
  <div class="space-y-2">
    <!-- 分组列表 -->
    <div
      v-if="groups.length > 0"
      class="max-h-32 overflow-y-auto space-y-1 border border-gray-200 dark:border-gray-600 rounded p-2"
    >
      <label
        v-for="g in groups"
        :key="g.id"
        class="flex items-center gap-2 cursor-pointer text-sm text-gray-700 dark:text-gray-300 hover:bg-gray-50 dark:hover:bg-gray-700 px-1 py-0.5 rounded"
      >
        <input
          type="checkbox"
          :checked="modelValue.includes(g.id)"
          :disabled="disabled || g.id === lockedGroupId"
          class="rounded border-gray-300"
          @change="toggleGroup(g.id)"
        />
        <span class="truncate">{{ g.name }}</span>
      </label>
    </div>
    <p v-else class="text-xs text-gray-400">暂无分组</p>

    <!-- 快速新建分组 -->
    <div class="flex items-center gap-2">
      <el-input
        v-model="newGroupName"
        :disabled="disabled"
        placeholder="新建分组名"
        size="small"
        class="flex-1"
        @keyup.enter="handleCreate"
      />
      <el-button
        size="small"
        :disabled="disabled || !newGroupName.trim()"
        @click="handleCreate"
      >
        + 新建分组
      </el-button>
    </div>
  </div>
</template>
