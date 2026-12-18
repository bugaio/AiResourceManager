<script setup lang="ts">
/** 为 Preset 添加资源：左右分栏 — 左侧按类型切换已有全局资源 + 本次新增的私有卡片，底部「新增私有」弹出独立对话框，右侧汇总 4 种类型的已选清单 */
import { ref, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { fetchResources, importBegin, importEnd } from '@/api/resource'
import { fetchGroups } from '@/api/group'
import {
  linkResources,
  listPresetResources,
  createPrivateResource,
  importPrivateSkill,
  importPrivateMdConfig,
  checkPresetConfigConflicts,
  type PresetConfigConflict,
} from '@/api/preset'
import type { LocalImportDraft, Resource, ResourceType } from '@/types/resource'
import CreatePrivateResourceDialog from './CreatePrivateResourceDialog.vue'
import ConfigConflictDialog from './ConfigConflictDialog.vue'

const props = defineProps<{
  visible: boolean
  presetID: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const dialogVisible = computed({
  get: () => props.visible,
  set: (val) => { if (!submitting.value) emit('update:visible', val) },
})

const TABS: { label: string; value: ResourceType }[] = [
  { label: 'Skill', value: 'skill' },
  { label: 'MdConfig', value: 'mdconfig' },
  { label: 'Config', value: 'config' },
  { label: 'Prompt', value: 'prompt' },
]

const ALL_TYPES: ResourceType[] = ['skill', 'mdconfig', 'config', 'prompt']

/** 本次面板中新建的私有资源（临时记录，尚未落库；确定时才真正创建） */
interface DraftPrivate {
  tempId: string
  type: ResourceType
  name: string
  description: string
  sourceResourceId?: string
  sourcePresetName?: string
  localImport?: LocalImportDraft
}

const currentType = ref<ResourceType>('skill')
/** 每个模块各自独立的搜索框内容（强制隔离，切换 tab 不共享、不清空） */
const searchInputs = ref<Record<ResourceType, string>>({
  skill: '', mdconfig: '', config: '', prompt: '',
})
/** 按类型缓存的全局资源列表（切换 tab 不清空，右侧可汇总） */
const globalLists = ref<Record<ResourceType, Resource[]>>({
  skill: [], mdconfig: [], config: [], prompt: [],
})
/** 选中实体独立缓存，不受当前搜索结果影响 */
const selectedGlobalById = ref<Record<ResourceType, Map<string, Resource>>>({
  skill: new Map(), mdconfig: new Map(), config: new Map(), prompt: new Map(),
})
const groupsByType = ref<Record<ResourceType, { id: string; name: string }[]>>({
  skill: [], mdconfig: [], config: [], prompt: [],
})
const collapsedGroups = ref<Set<string>>(new Set())
const loading = ref(false)
/** 按类型已勾选的全局资源 ID */
const checkedGlobalIds = ref<Record<ResourceType, Set<string>>>({
  skill: new Set(), mdconfig: new Set(), config: new Set(), prompt: new Set(),
})
/** preset 已有资源 ID（不可重复选择） */
const existingResourceIds = ref<Set<string>>(new Set())
/** preset 已有资源列表（右侧"已在 Preset 中"区展示） */
const existingResources = ref<Resource[]>([])
/** 本次新建的私有资源临时记录（尚未落库，仅本弹窗生命周期内有效） */
const draftPrivates = ref<DraftPrivate[]>([])
/** 已选中的私有临时记录 tempId（保存即自动选中，可移除） */
const checkedDraftIds = ref<Set<string>>(new Set())

const submitting = ref(false)

/** Config 冲突弹窗 */
const conflictVisible = ref(false)
const conflictList = ref<PresetConfigConflict[]>([])

/** 控制「新增私有」弹窗的当前类型；null = 关闭 */
const privateFormType = ref<ResourceType | null>(null)

const privateImportNames = computed(() => {
  const type = privateFormType.value
  return [
    ...existingResources.value.filter(r => r.owner_preset_id === props.presetID && r.type === type),
    ...draftPrivates.value.filter(d => d.type === type),
  ].map(r => r.name)
})

/** 生成本地临时 ID */
let draftSeq = 0
function nextTempId() {
  draftSeq += 1
  return `__draft_${Date.now()}_${draftSeq}`
}

let sessionSeq = 0
let globalRequestSeq = 0
/** 加载当前 type 的全局资源（按 type 独立缓存，切换 tab 保留） */
async function loadGlobal() {
  if (!props.visible) return
  const seq = ++globalRequestSeq
  const session = sessionSeq
  const type = currentType.value
  loading.value = true
  try {
    const search = searchInputs.value[type].trim() || undefined
    const first = await fetchResources({ type, page: 1, page_size: 100, search, include_links: true })
    const resources = [...(first.list || [])]
    for (let page = 2; resources.length < first.total; page++) {
      const next = await fetchResources({ type, page, page_size: 100, search, include_links: true })
      resources.push(...(next.list || []))
      if (!next.list?.length) break
    }
    const groupsFirst = await fetchGroups({ type, page: 1, page_size: 100 })
    const groups = [...(groupsFirst.list || [])]
    for (let page = 2; groups.length < groupsFirst.total; page++) {
      const next = await fetchGroups({ type, page, page_size: 100 })
      groups.push(...(next.list || []))
      if (!next.list?.length) break
    }
    if (seq === globalRequestSeq && session === sessionSeq) {
      globalLists.value[type] = resources
      groupsByType.value[type] = groups.map(({ id, name }) => ({ id, name }))
      for (const r of resources) {
        if (checkedGlobalIds.value[type].has(r.id)) selectedGlobalById.value[type].set(r.id, r)
      }
    }
  } catch (e: any) {
    if (seq !== globalRequestSeq || session !== sessionSeq) return
    ElMessage.error(e?.message || '加载失败')
    globalLists.value[type] = []
  } finally {
    if (seq === globalRequestSeq && session === sessionSeq) loading.value = false
  }
}

/** 加载 preset 已有资源（用于回显 + 禁用重复选择） */
async function loadExisting() {
  const session = sessionSeq
  const presetID = props.presetID
  try {
    const list = await listPresetResources(presetID)
    if (session !== sessionSeq) return
    existingResourceIds.value = new Set((list || []).map(r => r.id))
    existingResources.value = list || []
  } catch (_e) {
    if (session !== sessionSeq) return
    existingResourceIds.value = new Set()
    existingResources.value = []
  }
}

function resetSession() {
  currentType.value = 'skill'
  searchInputs.value = { skill: '', mdconfig: '', config: '', prompt: '' }
  for (const t of ALL_TYPES) {
    globalLists.value[t] = []
    checkedGlobalIds.value[t] = new Set()
    selectedGlobalById.value[t] = new Map()
    groupsByType.value[t] = []
  }
  draftPrivates.value = []
  checkedDraftIds.value = new Set()
  existingResources.value = []
  existingResourceIds.value = new Set()
  privateFormType.value = null
  conflictVisible.value = false
  if (props.visible) {
    loadGlobal()
    loadExisting()
  }
}
watch(() => [props.visible, props.presetID], () => {
  sessionSeq++
  privateFormType.value = null
  if (!submitting.value) resetSession()
}, { immediate: true, flush: 'sync' })

watch(currentType, () => {
  loadGlobal()
})

let searchTimer: ReturnType<typeof setTimeout> | null = null
watch(
  () => searchInputs.value[currentType.value],
  () => {
    if (searchTimer) clearTimeout(searchTimer)
    searchTimer = setTimeout(loadGlobal, 250)
  },
)

/** 当前 type 下的私有临时记录 */
const draftPrivatesOfCurrentType = computed(() =>
  draftPrivates.value.filter((d) => d.type === currentType.value),
)

/** 当前 type 下 preset 已有的资源（含私有 + 关联，回显 + 禁选） */
const existingOfCurrentType = computed(() =>
  existingResources.value.filter((r) => r.type === currentType.value && !r.owner_preset_id),
)
const visibleExistingResources = computed(() =>
  existingResources.value.filter((r) => !r.owner_preset_id),
)

/** 全局列表里需要剔除的 ID（已在 preset 的资源会单独在置顶区显示，避免重复） */
const existingIdsOfCurrentType = computed(() => {
  const s = new Set<string>()
  for (const r of existingOfCurrentType.value) s.add(r.id)
  return s
})

/** 左侧可勾选的全局资源（排除已在 preset 中的，那些在置顶「已有」区展示） */
const globalListVisible = computed(() =>
  globalLists.value[currentType.value].filter((r) => !existingIdsOfCurrentType.value.has(r.id)),
)
const resourceGroupTree = computed(() => {
  const type = currentType.value
  const groups = groupsByType.value[type]
  const resources = globalLists.value[type].filter(r => !existingResourceIds.value.has(r.id))
  return [
    ...groups.map(group => ({
      ...group,
      resources: resources.filter(r => r.group_links?.some(link => link.id === group.id)),
    })).filter(group => group.resources.length > 0),
    { id: '__ungrouped__', name: '未分组', resources: resources.filter(r => !r.group_links?.length) },
  ].filter(group => group.resources.length > 0)
})
function toggleGroupExpand(groupID: string) {
  const next = new Set(collapsedGroups.value)
  if (next.has(groupID)) next.delete(groupID)
  else next.add(groupID)
  collapsedGroups.value = next
}

/** 切换当前 type 下某个全局资源的选中（已在 preset 中的资源禁止操作） */
function toggleGlobal(r: Resource) {
  if (existingResourceIds.value.has(r.id)) return
  const type = currentType.value
  const ids = checkedGlobalIds.value[type]
  const next = new Set(ids)
  if (next.has(r.id)) {
    next.delete(r.id)
    selectedGlobalById.value[type].delete(r.id)
  } else {
    next.add(r.id)
    selectedGlobalById.value[type].set(r.id, r)
  }
  checkedGlobalIds.value[type] = next
}

/** 从右侧移除已选全局（仅本次新选的才能移除） */
function removeGlobal(id: string) {
  if (existingResourceIds.value.has(id)) return
  for (const t of ALL_TYPES) {
    const ids = checkedGlobalIds.value[t]
    if (ids.has(id)) {
      const next = new Set(ids)
      next.delete(id)
      checkedGlobalIds.value[t] = next
      selectedGlobalById.value[t].delete(id)
      return
    }
  }
}

/** 切换私有临时记录的选中 */
function toggleDraft(tempId: string) {
  const next = new Set(checkedDraftIds.value)
  if (next.has(tempId)) next.delete(tempId)
  else next.add(tempId)
  checkedDraftIds.value = next
}

/** 移除私有临时记录（彻底丢弃该草稿） */
function removeDraft(tempId: string) {
  draftPrivates.value = draftPrivates.value.filter((d) => d.tempId !== tempId)
  if (checkedDraftIds.value.has(tempId)) {
    const next = new Set(checkedDraftIds.value)
    next.delete(tempId)
    checkedDraftIds.value = next
  }
}

/** 汇总 4 个 type 的本次新选全局资源（排除已在 preset 中的，用于最终 link） */
const selectedGlobalResources = computed(() => {
  const out: Resource[] = []
  const existing = existingResourceIds.value
  for (const t of ALL_TYPES) {
    const ids = checkedGlobalIds.value[t]
    if (ids.size === 0) continue
    for (const r of selectedGlobalById.value[t].values()) {
      if (ids.has(r.id) && !existing.has(r.id)) out.push(r)
    }
  }
  return out
})

/** 已选中的私有临时记录 */
const selectedDrafts = computed(() =>
  draftPrivates.value.filter((d) => checkedDraftIds.value.has(d.tempId)),
)

/** 总待添加数（本次新选全局 + 已选私有草稿） */
const totalSelected = computed(
  () => selectedGlobalResources.value.length + selectedDrafts.value.length,
)

/** 底部「新增私有」按钮 → 打开对应类型的新对话框 */
function handleAddPrivate() {
  privateFormType.value = currentType.value
}

/** 私有资源弹窗保存：仅加一条临时记录，并自动选中（不调后端） */
function handlePrivateSaved(payload: Omit<DraftPrivate, 'tempId'>) {
  const draft: DraftPrivate = {
    tempId: nextTempId(),
    type: payload.type,
    name: payload.name,
    description: payload.description,
    sourceResourceId: payload.sourceResourceId,
    sourcePresetName: payload.sourcePresetName,
    localImport: payload.localImport,
  }
  draftPrivates.value.push(draft)
  const next = new Set(checkedDraftIds.value)
  next.add(draft.tempId)
  checkedDraftIds.value = next
  privateFormType.value = null
}

function handleCopiesSelected(resources: (Resource & { sourcePresetName: string })[]) {
  for (const r of resources) {
    if (draftPrivates.value.some((d) => d.sourceResourceId === r.id)) continue
    handlePrivateSaved({ type: r.type, name: r.name, description: r.description || '', sourceResourceId: r.id, sourcePresetName: r.sourcePresetName })
  }
}

function handleImportsSelected(drafts: LocalImportDraft[]) {
  for (const draft of drafts) {
    handlePrivateSaved({ type: draft.type, name: draft.name, description: draft.description, localImport: draft })
  }
}

/** 成功项立即从待提交集合消费，部分失败后重试只处理剩余项。 */
async function handleConfirm() {
  if (submitting.value) return
  if (totalSelected.value === 0) {
    ElMessage.warning('请至少选择或新建一个资源')
    return
  }
  const drafts = [...selectedDrafts.value]
  const globals = [...selectedGlobalResources.value]
  const presetID = props.presetID
  const session = sessionSeq
  let importLocked = false
  let completed = 0
  let currentName = ''
  submitting.value = true
  try {
    // 重新读取目标，名称检查只覆盖目标私有资源，与全局名称作用域保持一致。
    const existing = await listPresetResources(presetID)
    const names = new Set(existing.filter((r) => r.owner_preset_id === presetID).map((r) => `${r.type}\0${r.name}`))
    for (const d of drafts) {
      const key = `${d.type}\0${d.name}`
      if (names.has(key)) throw new Error(`同类型私有资源名称冲突：${d.name}${d.sourcePresetName ? `（来源：${d.sourcePresetName}）` : ''}，请取消冲突项后重试`)
      names.add(key)
    }
    const configIds = [
      ...globals.filter((r) => r.type === 'config').map((r) => r.id),
      ...drafts.filter((d) => d.type === 'config' && d.sourceResourceId).map((d) => d.sourceResourceId!),
    ]
    if (configIds.length > 0) {
      const res = await checkPresetConfigConflicts(presetID, configIds)
      if (res.has_conflict) {
        conflictList.value = res.conflicts
        conflictVisible.value = true
        return
      }
    }
    if (drafts.some(d => d.localImport)) {
      await importBegin().catch(() => {})
      importLocked = true
    }
    for (const d of drafts) {
      currentName = `${d.name}${d.sourcePresetName ? `（来源：${d.sourcePresetName}）` : ''}`
      const local = d.localImport
      const created = local?.type === 'skill' ? await importPrivateSkill(presetID, local)
        : local?.type === 'mdconfig' ? await importPrivateMdConfig(presetID, local)
        : await createPrivateResource(presetID, {
          type: d.type, name: d.name, description: d.description || undefined,
          source_resource_id: d.sourceResourceId,
        })
      if (session === sessionSeq) {
        removeDraft(d.tempId)
        existingResources.value.push(created)
        existingResourceIds.value.add(created.id)
      }
      completed++
    }
    const ids = globals.map((r) => r.id)
    if (ids.length > 0) {
      currentName = '全局资源关联'
      await linkResources(presetID, ids)
      if (session === sessionSeq) for (const r of globals) removeGlobal(r.id)
      completed += ids.length
    }
    ElMessage.success(`成功添加 ${completed} 个资源`)
    emit('success')
    if (session === sessionSeq) emit('update:visible', false)
  } catch (e: any) {
    if (completed > 0) {
      emit('success')
      if (session === sessionSeq) await loadExisting()
    }
    ElMessage.error(`${completed > 0 ? `已成功添加 ${completed} 个，剩余项保留待重试。` : ''}${currentName ? `${currentName}：` : ''}${e?.message || '添加失败'}`)
  } finally {
    if (importLocked) await importEnd().catch(() => {})
    submitting.value = false
    if (session !== sessionSeq) resetSession()
  }
}
</script>

<template>
  <el-dialog
    v-model="dialogVisible"
    class="preset-resource-dialog"
    title="添加资源到 Preset"
    width="860px"
    :close-on-click-modal="false"
    :close-on-press-escape="!submitting"
    :show-close="!submitting"
  >
    <fieldset :disabled="submitting" class="flex gap-4 h-[480px] min-w-0" :class="{ 'pointer-events-none': submitting }">
      <!-- 左侧 -->
      <div class="flex-1 min-w-0 flex flex-col border border-gray-200 dark:border-gray-700 rounded">
        <!-- type tab -->
        <div class="flex border-b border-gray-200 dark:border-gray-700">
          <button
            v-for="t in TABS"
            :key="t.value"
            class="flex-1 px-3 py-2 text-sm transition-colors"
            :class="
              currentType === t.value
                ? 'bg-blue-50 text-blue-600 dark:bg-blue-900/30 dark:text-blue-300 font-medium'
                : 'text-gray-600 dark:text-gray-300 hover:bg-gray-50 dark:hover:bg-gray-800'
            "
            @click="currentType = t.value"
          >
            {{ t.label }}
          </button>
        </div>
        <!-- 搜索 -->
        <div class="px-3 py-2 border-b border-gray-200 dark:border-gray-700">
          <el-input v-model="searchInputs[currentType]" size="small" placeholder="搜索..." clearable />
        </div>
        <!-- 资源列表 -->
        <div class="flex-1 overflow-y-auto px-2 py-1">
          <div v-if="loading" class="text-center text-xs text-gray-400 py-4">加载中...</div>
          <template v-else>
            <!-- 本次新建的私有卡片（置顶，已选中态可切换） -->
            <div
              v-for="d in draftPrivatesOfCurrentType"
              :key="d.tempId"
              class="flex items-center gap-2 px-2 py-1.5 rounded transition-colors cursor-pointer hover:bg-blue-50/60 dark:hover:bg-blue-900/20"
              @click="toggleDraft(d.tempId)"
            >
              <el-checkbox
                :model-value="checkedDraftIds.has(d.tempId)"
                @click.stop
                @change="toggleDraft(d.tempId)"
              />
              <div class="flex-1 min-w-0">
                <div class="text-sm text-gray-800 dark:text-gray-100 truncate flex items-center gap-1">
                  {{ d.name }}
                  <span class="text-[10px] px-1 rounded bg-blue-200 dark:bg-blue-800 text-blue-700 dark:text-blue-200 shrink-0">私有·{{ d.localImport ? '待导入' : d.sourceResourceId ? '待复制' : '待创建' }}</span>
                </div>
                <div v-if="d.sourcePresetName" class="text-xs text-gray-400 truncate">来源：{{ d.sourcePresetName }}</div>
                <div v-if="d.description" class="text-xs text-gray-400 truncate">{{ d.description }}</div>
              </div>
              <button
                class="text-gray-400 hover:text-red-500 text-xs shrink-0"
                title="丢弃"
                @click.stop="removeDraft(d.tempId)"
              >✕</button>
            </div>

            <!-- preset 已有资源（私有 + 关联，回显且禁选） -->
            <div
              v-for="r in existingOfCurrentType"
              :key="'exist-' + r.id"
              class="flex items-center gap-2 px-2 py-1.5 rounded bg-gray-100/60 dark:bg-gray-800/40 opacity-70 cursor-not-allowed"
            >
              <el-checkbox :model-value="true" disabled @click.stop />
              <div class="flex-1 min-w-0">
                <div class="text-sm text-gray-700 dark:text-gray-200 truncate flex items-center gap-1">
                  {{ r.name }}
                  <span
                    class="text-[10px] px-1 rounded shrink-0"
                    :class="r.owner_preset_id
                      ? 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
                      : 'bg-orange-100 text-orange-700 dark:bg-orange-900/40 dark:text-orange-300'"
                  >{{ r.owner_preset_id ? '私有' : '关联' }}</span>
                </div>
                <div v-if="r.description" class="text-xs text-gray-400 truncate">{{ r.description }}</div>
              </div>
              <span
                class="text-[10px] px-1.5 py-0.5 rounded bg-gray-200 dark:bg-gray-700 text-gray-500 dark:text-gray-400 shrink-0"
              >已在 Preset 中</span>
            </div>

            <div
              v-if="globalListVisible.length === 0 && draftPrivatesOfCurrentType.length === 0 && existingOfCurrentType.length === 0"
              class="text-center text-xs text-gray-400 py-4"
            >
              没有可选资源
            </div>
            <!-- 所有类型按分组展示；搜索时只保留有匹配资源的分组 -->
            <section v-for="group in resourceGroupTree" :key="`${currentType}-${group.id}`" class="mb-1">
              <button class="w-full flex items-center gap-1 px-2 py-1 text-xs font-medium text-gray-600 dark:text-gray-300 hover:bg-gray-50 dark:hover:bg-gray-800/50" @click="toggleGroupExpand(`${currentType}-${group.id}`)">
                <span class="transition-transform" :class="{ '-rotate-90': collapsedGroups.has(`${currentType}-${group.id}`) }">▾</span>
                <span>{{ group.name }}</span><span class="text-gray-400">({{ group.resources.length }})</span>
              </button>
              <div v-if="!collapsedGroups.has(`${currentType}-${group.id}`)">
                <div v-for="r in group.resources" :key="r.id" class="flex items-center gap-2 px-2 py-1.5 rounded transition-colors hover:bg-gray-50 dark:hover:bg-gray-800/50 cursor-pointer" @click="toggleGlobal(r)">
                  <el-checkbox :model-value="checkedGlobalIds[currentType].has(r.id)" @click.stop @change="toggleGlobal(r)" />
                  <div class="flex-1 min-w-0">
                    <div class="text-sm text-gray-800 dark:text-gray-100 truncate">{{ r.name }}</div>
                    <div v-if="r.description" class="text-xs text-gray-400 truncate">{{ r.description }}</div>
                  </div>
                </div>
              </div>
            </section>
          </template>
        </div>
        <!-- 底部：新增私有 → 弹出独立对话框 -->
        <div class="border-t border-gray-200 dark:border-gray-700 px-3 py-2">
          <el-button size="small" type="primary" plain @click="handleAddPrivate">
            + 新增私有 {{ currentType }}
          </el-button>
        </div>
      </div>

      <!-- 右侧 已选（汇总 4 种类型） -->
      <div class="w-72 flex flex-col border border-gray-200 dark:border-gray-700 rounded">
        <div
          class="px-3 py-2 text-sm font-medium text-gray-700 dark:text-gray-200 border-b border-gray-200 dark:border-gray-700"
        >
          已选 ({{ totalSelected }})
        </div>
        <div class="flex-1 overflow-y-auto px-2 py-1 space-y-1">
          <div v-if="totalSelected === 0 && visibleExistingResources.length === 0" class="text-center text-xs text-gray-400 py-6">
            尚未选择
          </div>

          <!-- 已在 Preset 中的资源（回显，不可操作） -->
          <div v-if="visibleExistingResources.length > 0" class="mb-2">
            <div class="text-[10px] uppercase tracking-wider text-gray-400 dark:text-gray-500 px-1 py-1">
              已在 Preset 中 ({{ visibleExistingResources.length }})
            </div>
            <div
              v-for="r in visibleExistingResources"
              :key="'e-' + r.id"
              class="flex items-center gap-2 px-2 py-1 rounded bg-gray-100/60 dark:bg-gray-800/40 opacity-70"
            >
              <span
                class="text-[10px] px-1 rounded bg-gray-200 dark:bg-gray-700 text-gray-600 dark:text-gray-300"
              >{{ r.type }}</span>
              <span class="text-xs text-gray-600 dark:text-gray-400 truncate flex-1">{{ r.name }}</span>
            </div>
          </div>

          <!-- 本次新选的全局资源 -->
          <div
            v-for="r in selectedGlobalResources"
            :key="'g-' + r.id"
            class="flex items-center justify-between gap-2 px-2 py-1 rounded bg-gray-50 dark:bg-gray-800/50"
          >
            <div class="flex-1 min-w-0">
              <span
                class="text-[10px] px-1 rounded bg-gray-200 dark:bg-gray-700 text-gray-600 dark:text-gray-300 mr-1"
              >{{ r.type }}</span>
              <span class="text-xs text-gray-700 dark:text-gray-200 truncate">{{ r.name }}</span>
            </div>
            <button
              class="text-gray-400 hover:text-red-500 text-xs"
              @click="removeGlobal(r.id)"
            >✕</button>
          </div>
          <!-- 已新建的私有资源（草稿，可移除） -->
          <div
            v-for="d in selectedDrafts"
            :key="'np-' + d.tempId"
            class="flex items-center justify-between gap-2 px-2 py-1 rounded bg-blue-50 dark:bg-blue-900/20"
          >
            <div class="flex-1 min-w-0">
              <span
                class="text-[10px] px-1 rounded bg-blue-200 dark:bg-blue-800 text-blue-700 dark:text-blue-200 mr-1"
              >{{ d.type }}·私有</span>
              <span class="text-xs text-gray-700 dark:text-gray-200 truncate">{{ d.name }}</span>
              <div v-if="d.sourcePresetName" class="text-xs text-gray-400 truncate">来源：{{ d.sourcePresetName }}</div>
            </div>
            <button
              class="text-gray-400 hover:text-red-500 text-xs"
              title="从已选移除（草稿保留在左侧）"
              @click="toggleDraft(d.tempId)"
            >✕</button>
          </div>
        </div>
      </div>
    </fieldset>

    <!-- 「新增私有」对话框（4 种类型统一：名称 + 描述，仅暂存不落库） -->
    <CreatePrivateResourceDialog
      v-if="privateFormType !== null"
      :visible="privateFormType !== null"
      :type="privateFormType"
      :preset-i-d="presetID"
      :excluded-source-ids="draftPrivates.flatMap((d) => d.sourceResourceId ? [d.sourceResourceId] : [])"
      :existing-names="privateImportNames"
      @update:visible="(val) => { if (!val) privateFormType = null }"
      @save="handlePrivateSaved"
      @copy="handleCopiesSelected"
      @import="handleImportsSelected"
    />

    <!-- Config 冲突提示弹窗 -->
    <ConfigConflictDialog
      v-model:visible="conflictVisible"
      :conflicts="conflictList"
      hint="新增的 config 有冲突，请移除后重试"
    />

    <template #footer>
      <el-button :disabled="submitting" @click="dialogVisible = false">取消</el-button>
      <el-button
        type="primary"
        :loading="submitting"
        :disabled="totalSelected === 0"
        @click="handleConfirm"
      >确定（添加 {{ totalSelected }} 个资源）</el-button>
    </template>
  </el-dialog>
</template>
