<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { deleteResource, fetchResources, getResource } from '@/api/resource'
import { useResourceStore } from '@/stores/resource'
import { useDeployStore } from '@/stores/deploy'
import { useSelectionStore } from '@/stores/selection'
import { useGroupStore } from '@/stores/group'
import { usePresetStore } from '@/stores/preset'
import type { Resource, ResourceType } from '@/types/resource'
import type { Group } from '@/types/group'

const props = defineProps<{ type: ResourceType }>()
const resourceStore = useResourceStore()
const deployStore = useDeployStore()
const selectionStore = useSelectionStore()
const groupStore = useGroupStore()
const presetStore = usePresetStore()
const sessionType = ref<ResourceType>(props.type)
const state = computed(() => resourceStore.states[sessionType.value])
const deleteStage = ref<'initial' | 'deployed'>('initial')
const deleteDialogVisible = ref(false)
const deleteCandidates = ref<Resource[]>([])
const deleteCheckedIds = ref<string[]>([])
const collapsedResourceIds = ref(new Set<string>())
const deleteErrors = ref<Record<string, string>>({})
const deleting = ref(false)
const mutationStarted = ref(false)
const loading = ref(false)
const loadError = ref('')
const progress = ref('')
const deleteTarget = ref<Group | null>(null)
// 打开弹窗时的分组，仅用于排除当前分组的冲突提示。
const contextGroupId = ref('0')
const deletedIds = ref(new Set<string>())
const requiredIds = ref<string[] | null>(null)
const deployedIds = ref(new Set<string>())
const groupOnlyRetry = ref(false)
let requestSequence = 0
const selectable = computed(() => deleteTarget.value !== null || deleteStage.value === 'deployed')
const selectableCandidates = computed(() => deleteCandidates.value.filter((resource) => !deleteTarget.value || !resource.owner_preset_id))
const selectableCheckedCount = computed(() => selectableCandidates.value.filter((resource) => deleteCheckedIds.value.includes(resource.id)).length)
const deleteAllChecked = computed(() => selectableCandidates.value.length > 0 && selectableCheckedCount.value === selectableCandidates.value.length)
const deleteIndeterminate = computed(() => selectableCheckedCount.value > 0 && !deleteAllChecked.value)
const remainingCount = computed(() => requiredIds.value?.filter((id) => !deletedIds.value.has(id)).length || 0)

function toggleResourceDetails(id: string) {
  if (collapsedResourceIds.value.has(id)) collapsedResourceIds.value.delete(id)
  else collapsedResourceIds.value.add(id)
}

function resetDelete() {
  requestSequence++
  sessionType.value = props.type
  contextGroupId.value = '0'
  deleteStage.value = 'initial'
  deleteCandidates.value = []
  deleteCheckedIds.value = []
  collapsedResourceIds.value = new Set()
  deleteErrors.value = {}
  deletedIds.value = new Set()
  deployedIds.value = new Set()
  requiredIds.value = null
  groupOnlyRetry.value = false
  loadError.value = ''
  progress.value = ''
  loading.value = false
}

/** 顺序分页：每页一次批量关联查询，不逐资源请求详情。 */
async function loadGroupMembers(sequence: number): Promise<Resource[] | null> {
  const group = deleteTarget.value
  if (!group) return null
  const members = new Map<string, Resource>()
  let expectedTotal: number | undefined
  for (let page = 1; ; page++) {
    const result = await fetchResources({ type: sessionType.value, group_id: group.id, owner_preset_id: '', include_links: true, page, page_size: 100 })
    if (sequence !== requestSequence || !deleteDialogVisible.value) return null
    if (expectedTotal !== undefined && result.total !== expectedTotal) throw new Error('分组成员正在变化，请重试加载')
    expectedTotal = result.total
    if (!Number.isInteger(expectedTotal) || expectedTotal < 0) throw new Error('资源总数异常，请重试')
    const before = members.size
    assertLinksLoaded(result.list)
    for (const resource of result.list) members.set(resource.id, resource)
    progress.value = `已加载 ${members.size} / ${expectedTotal} 个资源`
    if (members.size === expectedTotal) return [...members.values()]
    if (members.size > expectedTotal || members.size === before || result.list.length < 100) throw new Error('资源分页不完整，请重试加载')
  }
}

async function reloadGroup() {
  if (loading.value || deleting.value || !deleteTarget.value) return
  const sequence = ++requestSequence
  loading.value = true
  loadError.value = ''
  try {
    const members = await loadGroupMembers(sequence)
    if (!members) return
    deleteCandidates.value = members
    deleteCheckedIds.value = deleteCheckedIds.value.filter((id) => members.some((resource) => resource.id === id))
  } catch (e: any) {
    if (sequence === requestSequence) loadError.value = e?.message || '加载资源关联失败，请重试'
  } finally {
    if (sequence === requestSequence) loading.value = false
  }
}

async function openGroup(group: Group) {
  if (deleting.value) return
  resetDelete()
  deleteTarget.value = group
  contextGroupId.value = group.id
  deleteDialogVisible.value = true
  await reloadGroup()
}

function assertLinksLoaded(resources: Resource[]) {
  if (resources.some((resource) => !Array.isArray(resource.group_links) || !Array.isArray(resource.preset_links))) {
    throw new Error('后端未返回完整分组和 Preset 关联，已阻止删除；请确认后端已更新后重试')
  }
}

async function requestDelete(ids: string[], currentGroupId = '0') {
  if (deleting.value || deleteDialogVisible.value || ids.length === 0) return
  resetDelete()
  contextGroupId.value = currentGroupId
  deleteTarget.value = null
  loading.value = true
  deleteDialogVisible.value = true
  const sequence = requestSequence
  try {
    // 普通跨页选择也限制并发；分组入口始终使用批量分页接口。
    const resources: Resource[] = []
    for (const id of new Set(ids)) {
      const resource = await getResource(id)
      if (sequence !== requestSequence || !deleteDialogVisible.value) return
      assertLinksLoaded([resource])
      resources.push(resource)
      progress.value = `已加载 ${resources.length} / ${new Set(ids).size} 个资源`
    }
    deleteCandidates.value = resources
  } catch (e: any) {
    if (sequence === requestSequence) {
      ElMessage.error(e?.message || '加载待删除资源失败，请重试')
      deleteDialogVisible.value = false
    }
  } finally {
    if (sequence === requestSequence) loading.value = false
  }
}

function toggleDeleteAll(checked: boolean | string | number) {
  if (deleting.value || loading.value || !selectable.value) return
  deleteCheckedIds.value = checked ? selectableCandidates.value.map((resource) => resource.id) : []
}
function toggleDeleteOne(id: string, checked: boolean | string | number) {
  if (deleting.value || loading.value || !selectableCandidates.value.some((resource) => resource.id === id)) return
  deleteCheckedIds.value = checked ? [...new Set([...deleteCheckedIds.value, id])] : deleteCheckedIds.value.filter((value) => value !== id)
}
function closeDeleteDialog() {
  if (!deleting.value) deleteDialogVisible.value = false
}
function associationSnapshot(resources: Resource[], selected: Set<string>): string {
  const links = (items?: Array<{ id: string; name: string }>) => (items || []).map(({ id, name }) => [id, name]).sort((a, b) => JSON.stringify(a).localeCompare(JSON.stringify(b)))
  return JSON.stringify(resources.map((resource) => [resource.id, selected.has(resource.id) ? [resource.name, links(resource.group_links), links(resource.preset_links)] : null]).sort((a, b) => String(a[0]).localeCompare(String(b[0]))))
}

async function refreshDeleted(ids: Set<string>) {
  if (ids.size === 0) return
  presetStore.removeDeletedResources(ids)
  for (const id of ids) {
    if (selectionStore.selectedIdsForType(sessionType.value).has(id)) selectionStore.toggleForType(sessionType.value, id)
  }
  await Promise.all([
    resourceStore.fetchResources(sessionType.value), deployStore.fetchTargets(),
    groupStore.fetchGroups(), presetStore.fetchPresets(), presetStore.loadCurrentResources(),
  ]).catch((e: any) => ElMessage.error(`删除已完成，刷新列表失败：${e?.message || '请刷新页面'}`))
  if (state.value.resources.length === 0 && state.value.page > 1) {
    resourceStore.setPage(Math.max(1, Math.ceil(state.value.total / resourceStore.pageSize)), sessionType.value)
  }
}

async function finishGroup() {
  const group = deleteTarget.value
  if (!group) return
  groupOnlyRetry.value = true
  mutationStarted.value = true
  try {
    await groupStore.deleteGroup(group.id)
    if (state.value.currentGroupId === group.id) resourceStore.setGroupId('0', sessionType.value)
    await Promise.all([resourceStore.fetchResources(sessionType.value), deployStore.fetchTargets()])
      .catch((e: any) => ElMessage.error(`分组已删除，刷新列表失败：${e?.message || '请刷新页面'}`))
    deleteDialogVisible.value = false
    ElMessage.success('分组已删除')
  } catch (e: any) {
    loadError.value = e?.message || '分组删除失败，请重试；已删除资源不会重复删除'
  }
}

async function confirmDelete() {
  if (deleting.value || loading.value || !deleteDialogVisible.value || (loadError.value && !groupOnlyRetry.value)) return
  deleting.value = true
  mutationStarted.value = false
  deleteErrors.value = {}
  loadError.value = ''
  const sequence = requestSequence
  try {
    if (groupOnlyRetry.value) { await finishGroup(); return }
    const checked = new Set(deleteCheckedIds.value)
    if (deleteTarget.value) {
      const members = await loadGroupMembers(sequence)
      if (!members) return
      if (associationSnapshot(members, checked) !== associationSnapshot(deleteCandidates.value, checked)) {
        deleteCandidates.value = members
        deleteCheckedIds.value = deleteCheckedIds.value.filter((id) => members.some((resource) => resource.id === id))
        ElMessage.warning('成员或所选资源的关联已变化，已更新名单，请重新确认')
        return
      }
    }
    const deploymentConfirmed = deleteStage.value === 'deployed'
    const resources = selectableCandidates.value.filter((resource) => !selectable.value || checked.has(resource.id))
    if (deleteTarget.value) requiredIds.value = [...new Set([...(requiredIds.value || []), ...resources.map((resource) => resource.id)])]
    if (deleteTarget.value && resources.length === 0 && requiredIds.value?.length === 0) { await finishGroup(); return }
    if (resources.length === 0) return
    const justDeleted = new Set<string>()
    const deployed: Resource[] = []
    mutationStarted.value = true
    for (const resource of resources) {
      progress.value = `正在处理 ${justDeleted.size + deployed.length + Object.keys(deleteErrors.value).length + 1} / ${resources.length}`
      const result = await doDelete(resource, deploymentConfirmed && (!deleteTarget.value || deployedIds.value.has(resource.id)))
      if (result === 'deployed') { deployed.push(resource); deployedIds.value.add(resource.id) }
      else if (result === 'deleted') { justDeleted.add(resource.id); deletedIds.value.add(resource.id) }
    }
    deleteCandidates.value = deleteCandidates.value.filter((resource) => !justDeleted.has(resource.id))
    deleteCheckedIds.value = deleteCheckedIds.value.filter((id) => !justDeleted.has(id))
    await refreshDeleted(justDeleted)
    const failed = Object.keys(deleteErrors.value).length
    if (deployed.length > 0) {
      deleteStage.value = 'deployed'
      if (!deleteTarget.value) {
        for (const resource of deleteCandidates.value) {
          if (deleteErrors.value[resource.id]) ElMessage.error(`「${resource.name}」：${deleteErrors.value[resource.id]}，可在资源列表重试`)
        }
        deleteCandidates.value = deployed
      }
      deleteCheckedIds.value = [...new Set([...deleteCheckedIds.value, ...deployed.map((resource) => resource.id)])]
      ElMessage.warning(`已删除 ${deletedIds.value.size} 个资源；已部署项需再次确认${deleteTarget.value ? '，分组尚未删除' : ''}`)
    } else if (deleteTarget.value) {
      if (remainingCount.value === 0) await finishGroup()
      else ElMessage.warning(`已删除 ${deletedIds.value.size} 个资源，未删 ${remainingCount.value} 个；分组保留，可重试`)
    } else if (failed === 0) {
      deleteDialogVisible.value = false
      ElMessage.success(`已删除 ${deletedIds.value.size} 个资源`)
    } else ElMessage.warning(`已删除 ${deletedIds.value.size} 个资源，${failed} 个失败，可重试`)
  } catch (e: any) {
    if (sequence === requestSequence) loadError.value = e?.message || '查询关联失败，已阻止删除，请重试'
  } finally {
    deleting.value = false
    mutationStarted.value = false
  }
}

/** 1004 在后端任何变更前返回；第二次确认才允许撤销部署。 */
async function doDelete(resource: Resource, deploymentConfirmed: boolean): Promise<'deleted' | 'deployed' | 'failed'> {
  try {
    await deleteResource(resource.id, { confirm: deploymentConfirmed, unlink: true })
    return 'deleted'
  } catch (e: any) {
    if (e?.code === 1004 && !deploymentConfirmed) return 'deployed'
    deleteErrors.value[resource.id] = e?.message || '删除失败，请重试'
    return 'failed'
  }
}

watch(deleteDialogVisible, (visible) => { if (!visible) { requestSequence++; loading.value = false } })
function handleTypeChange() {
  // 写入开始后锁定原类型；只读预检仍必须失效，不能在切类型后继续删除。
  if (mutationStarted.value) return
  requestSequence++
  loading.value = false
  deleteDialogVisible.value = false
}
watch(() => props.type, handleTypeChange)
defineExpose({ requestDelete, openGroup })
</script>

<template>
  <el-dialog v-model="deleteDialogVisible" :title="deleteTarget ? `删除分组「${deleteTarget.name}」` : (deleteStage === 'initial' ? '确认删除' : '资源存在关联部署，需确认删除')"
    width="600px" class="resource-delete-dialog" top="5vh" append-to-body :close-on-click-modal="false" :close-on-press-escape="!deleting" :show-close="!deleting">
    <el-alert type="warning" :closable="false" class="mb-3">
      <template #title>{{ deleteTarget ? '默认仅删除分组；勾选后同步永久删除资源' : '将永久删除以下资源及内容' }}</template>
      删除资源将解除所有分组和 Preset 关联。已部署资源需再次确认后撤销部署；未勾选项保留。查询不是事务，执行以服务端实时检查为准。
    </el-alert>
    <p v-if="deleteStage === 'deployed'" class="text-red-600 dark:text-red-400">已部署项需再次勾选确认；取消或取消部分勾选将保留分组。</p>
    <p v-if="requiredIds !== null" aria-live="polite">已删 {{ deletedIds.size }} 个，未删 {{ remainingCount }} 个选中资源。成功删除不可回滚。</p>
    <p v-if="loading || deleting" role="status" aria-live="polite">{{ progress || '正在加载资源及关联…' }}</p>
    <div v-if="loadError" role="alert" class="text-red-600 dark:text-red-400 mb-2">{{ loadError }} <el-button v-if="!groupOnlyRetry" :disabled="loading || deleting" @click="reloadGroup">重新加载</el-button></div>
    <div v-if="selectable && !groupOnlyRetry" class="flex items-center justify-between mb-2">
      <el-checkbox :model-value="deleteAllChecked" :indeterminate="deleteIndeterminate" :disabled="loading || deleting || !!loadError" @change="toggleDeleteAll">全选同步删除资源</el-checkbox>
      <span aria-live="polite">已选 {{ selectableCheckedCount }} / {{ selectableCandidates.length }} 个可删除资源（共 {{ deleteCandidates.length }} 个成员）</span>
    </div>
    <div class="resource-delete-list overflow-y-auto overscroll-contain rounded-lg bg-gray-100 dark:bg-gray-950 p-3 space-y-4">
      <article v-for="(resource, index) in deleteCandidates" :key="resource.id" class="overflow-hidden rounded-lg border border-solid border-gray-300 dark:border-gray-600 bg-white dark:bg-gray-900 shadow-sm">
        <header class="flex items-start gap-3 bg-gray-200 dark:bg-gray-700 px-4 py-3">
          <span class="shrink-0 rounded bg-white dark:bg-gray-900 px-2 py-1 text-xs font-semibold text-gray-600 dark:text-gray-300">{{ index + 1 }}</span>
          <div class="min-w-0 flex-1">
            <div class="mb-1 text-xs text-gray-500 dark:text-gray-400">待删除资源</div>
            <el-checkbox v-if="selectable" :model-value="deleteCheckedIds.includes(resource.id)" @change="(value: boolean | string | number) => toggleDeleteOne(resource.id, value)" :disabled="loading || deleting || !!loadError || groupOnlyRetry || (!!deleteTarget && !!resource.owner_preset_id)" class="!h-auto max-w-full"><span class="font-semibold text-base whitespace-normal [overflow-wrap:anywhere]">{{ resource.name }}</span></el-checkbox>
            <div v-else class="text-base font-semibold text-gray-900 dark:text-gray-100 [overflow-wrap:anywhere]">{{ resource.name }}</div>
          </div>
          <button type="button" class="sidebar-button shrink-0 flex items-center gap-1 rounded px-2 py-1 text-xs text-gray-600 dark:text-gray-300 hover:bg-gray-300 dark:hover:bg-gray-600" :aria-expanded="!collapsedResourceIds.has(resource.id)" :aria-controls="`resource-associations-${resource.id}`" :aria-label="`${collapsedResourceIds.has(resource.id) ? '展开' : '收起'}「${resource.name}」的关联信息`" @click="toggleResourceDetails(resource.id)">
            {{ collapsedResourceIds.has(resource.id) ? '展开' : '收起' }}
            <svg aria-hidden="true" viewBox="0 0 16 16" class="h-4 w-4" :class="{ 'rotate-180': collapsedResourceIds.has(resource.id) }" fill="none" stroke="currentColor" stroke-width="1.5"><path d="m4 10 4-4 4 4" /></svg>
          </button>
        </header>
        <p v-if="deleteTarget && resource.owner_preset_id" class="m-0 px-4 py-3 text-sm text-amber-700 dark:text-amber-400">Preset 私有资源不可在此删除；删除分组仅解除其分组关联，请在所属 Preset 中管理。</p>
        <div v-if="!deleteTarget || deleteCheckedIds.includes(resource.id)" v-show="!collapsedResourceIds.has(resource.id)" :id="`resource-associations-${resource.id}`" class="p-4 space-y-4">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">删除将影响以下关联</div>
          <section v-if="resource.group_links?.some((group) => group.id !== contextGroupId)" class="min-w-0 rounded-md bg-amber-50 dark:bg-amber-950/30 p-3" aria-label="其他分组">
            <div class="mb-2 flex items-center gap-2 text-xs font-medium text-amber-700 dark:text-amber-400">
              <span>其他分组</span>
              <span class="rounded-full bg-amber-100 dark:bg-amber-900/40 px-2 py-0.5">{{ resource.group_links.filter((group) => group.id !== contextGroupId).length }}</span>
            </div>
            <ul class="m-0 p-0 list-none space-y-1.5">
              <li v-for="group in resource.group_links.filter((group) => group.id !== contextGroupId)" :key="group.id" class="rounded bg-white dark:bg-gray-900 px-3 py-2 text-sm text-gray-800 dark:text-gray-200 whitespace-normal [overflow-wrap:anywhere]">{{ group.name }}</li>
            </ul>
          </section>
          <section v-if="resource.preset_links?.length" class="min-w-0 rounded-md bg-violet-50 dark:bg-violet-950/30 p-3" aria-label="关联 Preset">
            <div class="mb-2 flex items-center gap-2 text-xs font-medium text-violet-700 dark:text-violet-400">
              <span>关联 Preset</span>
              <span class="rounded-full bg-violet-100 dark:bg-violet-900/40 px-2 py-0.5">{{ resource.preset_links.length }}</span>
            </div>
            <ul class="m-0 p-0 list-none space-y-1.5">
              <li v-for="preset in resource.preset_links" :key="preset.id" class="rounded bg-white dark:bg-gray-900 px-3 py-2 text-sm text-gray-800 dark:text-gray-200 whitespace-normal [overflow-wrap:anywhere]">{{ preset.name }}</li>
            </ul>
          </section>
          <p v-if="Array.isArray(resource.group_links) && Array.isArray(resource.preset_links) && !resource.group_links.some((group) => group.id !== contextGroupId) && !resource.preset_links.length" class="m-0 text-green-700 dark:text-green-400"><span aria-label="无其他关联">&#x2705;</span> 无其他分组或 Preset 关联</p>
        </div>
        <p v-if="deleteErrors[resource.id]" role="alert" class="m-0 px-4 py-3 text-red-600 dark:text-red-400 [overflow-wrap:anywhere]">{{ deleteErrors[resource.id] }}</p>
      </article>
      <p v-if="!loading && !loadError && !deleteCandidates.length">无资源</p>
    </div>
    <template #footer>
      <el-button :disabled="deleting" @click="closeDeleteDialog">取消</el-button>
      <el-button type="danger" :loading="deleting" :disabled="loading || (!!loadError && !groupOnlyRetry) || (!deleteTarget && deleteCandidates.length === 0) || (deleteStage === 'deployed' && deleteCheckedIds.length === 0 && !groupOnlyRetry)" @click="confirmDelete">{{ groupOnlyRetry ? '重试删除分组' : '确定删除' }}</el-button>
    </template>
  </el-dialog>
</template>
