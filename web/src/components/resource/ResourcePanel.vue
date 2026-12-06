<script setup lang="ts">
/** 单个资源类型的完整面板：搜索 + 新建 + 导入 + 列表 + 分页 + 批量栏
 *
 * 每个 ResourceType(skill/mdconfig/config/prompt) 各渲染一个独立实例,
 * 由 ResourcesView 用 <keep-alive> 缓存。搜索框是本组件内的本地 ref,
 * 物理隔离 —— 切换模块时各自的搜索内容原地保留,不会触发其他模块筛选。
 */
import { ref, computed, watch, onActivated } from 'vue'
import { ElMessage } from 'element-plus'
import ResourceGrid from '@/components/resource/ResourceGrid.vue'
import ResourceList from '@/components/resource/ResourceList.vue'
import GroupDescription from '@/components/resource/GroupDescription.vue'
import EmptyState from '@/components/resource/EmptyState.vue'
import BatchBar from '@/components/common/BatchBar.vue'
import ResourceForm from '@/components/resource/ResourceForm.vue'
import ImportSkillDialog from '@/components/resource/ImportSkillDialog.vue'
import ImportAgentDialog from '@/components/resource/ImportAgentDialog.vue'
import EditorDrawer from '@/components/editor/EditorDrawer.vue'
import DeployDialog from '@/components/deploy/DeployDialog.vue'
import ResourceLinksDialog from '@/components/resource/ResourceLinksDialog.vue'
import { useUiStore } from '@/stores/ui'
import { useResourceStore } from '@/stores/resource'
import { useDeployStore } from '@/stores/deploy'
import { useSelectionStore } from '@/stores/selection'
import { usePresetStore } from '@/stores/preset'
import { usePathGroupStore } from '@/stores/pathGroup'
import { deleteResource, getResource } from '@/api/resource'
import { useGroupStore } from '@/stores/group'
import type { Resource, ResourceType } from '@/types/resource'

const props = defineProps<{ type: ResourceType }>()

const uiStore = useUiStore()
const resourceStore = useResourceStore()
const deployStore = useDeployStore()
const selectionStore = useSelectionStore()
const groupStore = useGroupStore()
const presetStore = usePresetStore()
const pathGroupStore = usePathGroupStore()

/** 本面板自己 type 的状态桶(直接寻址,不依赖全局 currentType) */
const state = computed(() => resourceStore.states[props.type])

// 本面板独立的搜索框(物理隔离,keep-alive 缓存后原地保留)
const searchInput = ref('')

// 资源表单状态
const formVisible = ref(false)
const formMode = ref<'create' | 'edit'>('create')
const formResource = ref<Resource | undefined>()

// 编辑器抽屉状态
const editorVisible = ref(false)
const editorResourceId = ref('')

// 部署对话框状态
const deployDialogVisible = ref(false)
const deployResources = ref<Resource[]>([])
const deployGroupId = ref<string | undefined>(undefined)

// 首次确认只列名单；确认后仅将已部署项集中交给第二次勾选确认。
const deleteStage = ref<'initial' | 'deployed'>('initial')
const deleteDialogVisible = ref(false)
const deleteCandidates = ref<Resource[]>([])
const deleteCheckedIds = ref<string[]>([])
const deleteErrors = ref<Record<string, string>>({})
const deleting = ref(false)
const deleteAllChecked = computed(() => deleteCandidates.value.length > 0 &&
  deleteCheckedIds.value.length === deleteCandidates.value.length)
const deleteIndeterminate = computed(() => deleteCheckedIds.value.length > 0 && !deleteAllChecked.value)

// 查看关联对话框
const linksDialogVisible = ref(false)
const linksResource = ref<Resource | null>(null)

// 导入相关(仅 skill / mdconfig)
const importInputRef = ref<HTMLInputElement | null>(null)
const importSkillVisible = ref(false)
const importAgentVisible = ref(false)
const importFiles = ref<File[]>([])
const importRootName = ref('')

const canImport = computed(() => props.type === 'skill' || props.type === 'mdconfig')

// 筛选分组下拉（仅「全部」下可用）
const filterPopoverVisible = ref(false)
const filterGroupIds = computed(() => state.value.filterGroupIds)

/** 是否已勾选全部分组 */
const isAllGroupsChecked = computed(() =>
  groupStore.groups.length > 0 && filterGroupIds.value.length === groupStore.groups.length
)
/** 半选态 */
const isGroupsIndeterminate = computed(() => {
  const n = filterGroupIds.value.length
  return n > 0 && n < groupStore.groups.length
})

/** 单个分组勾选切换 */
function handleToggleGroup(id: string, checked: boolean) {
  const set = new Set(filterGroupIds.value)
  if (checked) set.add(id)
  else set.delete(id)
  resourceStore.setFilterGroupIds([...set], props.type)
}

/** 全选 / 取消全选 */
function handleToggleAllGroups(val: any) {
  if (val) {
    resourceStore.setFilterGroupIds(groupStore.groups.map((g) => g.id), props.type)
  } else {
    resourceStore.setFilterGroupIds([], props.type)
  }
}

/** 清除筛选 */
function handleClearFilter() {
  resourceStore.setFilterGroupIds([], props.type)
}

/** 触发系统目录选择 */
function handleImportClick() {
  if (importInputRef.value) {
    importInputRef.value.value = ''
    importInputRef.value.click()
  }
}

/** 用户选完目录: 收集 File[] 后打开对应导入弹窗 */
function handleImportFilesChange(e: Event) {
  const input = e.target as HTMLInputElement
  const fl = input.files
  if (!fl || fl.length === 0) return
  const arr = Array.from(fl)
  const first = arr[0].webkitRelativePath.split('/')[0] || ''
  importFiles.value = arr
  importRootName.value = first
  if (props.type === 'skill') importSkillVisible.value = true
  else if (props.type === 'mdconfig') importAgentVisible.value = true
}

/** 导入成功后刷新列表 */
function handleImportSuccess() {
  resourceStore.fetchResources(props.type)
  groupStore.fetchGroups()
}

/** 全选状态 */
const isAllSelected = computed(() => {
  const list = state.value.resources
  return list.length > 0 && list.every((r) => selectionStore.selectedIdsForType(props.type).has(r.id))
})

/** 半选状态 */
const isIndeterminate = computed(() => {
  const list = state.value.resources
  const selected = list.filter((r) => selectionStore.selectedIdsForType(props.type).has(r.id)).length
  return selected > 0 && selected < list.length
})

/** 全选/取消全选 */
function handleSelectAll(val: boolean | string | number) {
  if (val) {
    selectionStore.selectAllForType(props.type, state.value.resources.map((r) => r.id))
  } else {
    selectionStore.clearForType(props.type)
  }
}

/** 切换「仅看未分组」筛选 */
function handleUngroupedChange(val: boolean | string | number) {
  resourceStore.setUngroupedOnly(!!val, props.type)
}

// 搜索 → 写入本 type 的 store(store 内部按 type 独立防抖)
watch(searchInput, (val) => {
  resourceStore.setSearch(val, props.type)
})

/** 分页变化 */
function handlePageChange(p: number) {
  resourceStore.setPage(p, props.type)
}

/** 打开新建表单 */
function handleCreate() {
  formMode.value = 'create'
  formResource.value = undefined
  formVisible.value = true
}

/** 编辑资源信息 */
function handleEdit(resource: Resource) {
  formMode.value = 'edit'
  formResource.value = resource
  formVisible.value = true
}

/** 打开编辑内容抽屉 */
function handleEditContent(resource: Resource) {
  editorResourceId.value = resource.id
  editorVisible.value = true
}

/** 查看该资源关联的 Preset（需 preset 列表含 deployments + 路径组数据） */
async function handleViewLinks(resource: Resource) {
  linksResource.value = resource
  linksDialogVisible.value = true
  // 刷新数据：资源列表(拿最新 preset_links) + preset(含 deployments) + 路径组
  await Promise.all([
    resourceStore.fetchResources(props.type),
    presetStore.fetchPresets(),
    pathGroupStore.fetchPathGroups(),
  ])
  // 列表刷新后对象引用已变，用最新的资源对象重新指向(preset_links 才是最新的)
  const fresh = resourceStore.states[props.type].resources.find((r) => r.id === resource.id)
  if (fresh) linksResource.value = fresh
}

/** 取消关联后刷新资源列表 + preset，使查看关联弹窗内容同步更新(已取消的那条消失) */
async function handleUnlinked() {
  const id = linksResource.value?.id
  await Promise.all([resourceStore.fetchResources(props.type), presetStore.fetchPresets()])
  if (id) {
    const fresh = resourceStore.states[props.type].resources.find((r) => r.id === id)
    linksResource.value = fresh || null
  }
}

/** 表单/编辑器保存成功后刷新列表 */
function handleRefresh() {
  resourceStore.fetchResources(props.type)
}

/** 单项、批量共用完整名单确认及后端的关联风险检查。 */
async function handleDelete(resource: Resource) {
  await requestDelete([resource.id])
}

async function handleBatchDelete() {
  await requestDelete(Array.from(selectionStore.selectedIdsForType(props.type)))
}

async function requestDelete(ids: string[]) {
  if (deleting.value || deleteDialogVisible.value || ids.length === 0) return
  deleting.value = true
  try {
    // 选择可以跨页和搜索；任一详情加载失败时整批停止，不能漏列后继续删除。
    const resources = await Promise.all([...new Set(ids)].map((id) => getResource(id)))
    deleteStage.value = 'initial'
    deleteCandidates.value = resources
    deleteCheckedIds.value = []
    deleteErrors.value = {}
    deleteDialogVisible.value = true
  } catch (e: any) {
    ElMessage.error(e?.message || '加载待删除资源失败，请重试')
  } finally {
    deleting.value = false
  }
}

function toggleDeleteAll(checked: boolean | string | number) {
  if (deleting.value || deleteStage.value !== 'deployed') return
  deleteCheckedIds.value = checked ? deleteCandidates.value.map((resource) => resource.id) : []
}

function closeDeleteDialog() {
  if (!deleting.value) deleteDialogVisible.value = false
}

async function confirmDelete() {
  if (deleting.value || !deleteDialogVisible.value) return
  const deploymentConfirmed = deleteStage.value === 'deployed'
  const checked = new Set(deleteCheckedIds.value)
  const resources = deleteCandidates.value.filter((resource) => !deploymentConfirmed || checked.has(resource.id))
  if (resources.length === 0) return
  deleting.value = true
  deleteErrors.value = {}
  const deletedIds = new Set<string>()
  const deployed: Resource[] = []
  try {
    for (const resource of resources) {
      const result = await doDelete(resource, deploymentConfirmed)
      if (result === 'deployed') {
        deployed.push(resource)
      } else if (result === 'deleted') {
        deletedIds.add(resource.id)
        if (selectionStore.selectedIdsForType(props.type).has(resource.id)) {
          selectionStore.toggleForType(props.type, resource.id)
        }
      }
    }
    deleteCandidates.value = deleteCandidates.value.filter((resource) => !deletedIds.has(resource.id))
    deleteCheckedIds.value = deleteCheckedIds.value.filter((id) => !deletedIds.has(id))
    if (deletedIds.size > 0) {
      await Promise.all([
        resourceStore.fetchResources(props.type), deployStore.fetchTargets(),
        groupStore.fetchGroups(), presetStore.fetchPresets(),
      ]).catch((e: any) => ElMessage.error(`删除已完成，刷新列表失败：${e?.message || '请刷新页面'}`))
      if (state.value.resources.length === 0 && state.value.page > 1) {
        resourceStore.setPage(Math.max(1, Math.ceil(state.value.total / resourceStore.pageSize)), props.type)
      }
    }
    const failed = resources.length - deletedIds.size - deployed.length
    if (deployed.length > 0) {
      // 所有已部署项只集中确认一次；首次检查不会撤销部署或解除其 Preset 关联。
      for (const resource of deleteCandidates.value) {
        if (deleteErrors.value[resource.id]) {
          ElMessage.error(`「${resource.name}」：${deleteErrors.value[resource.id]}，可在资源列表重试`)
        }
      }
      deleteStage.value = 'deployed'
      deleteCandidates.value = deployed
      deleteCheckedIds.value = deployed.map((resource) => resource.id)
      if (deletedIds.size > 0) ElMessage.success(`已删除 ${deletedIds.size} 个未部署资源，其余已部署项请再次确认`)
    } else if (failed === 0) {
      deleteDialogVisible.value = false
      ElMessage.success(`已删除 ${deletedIds.size} 个资源`)
    } else {
      ElMessage.warning(`已删除 ${deletedIds.size} 个资源，${failed} 个失败，可在列表中重试`)
    }
  } finally {
    deleting.value = false
  }
}

/** 首次仅授权删除未部署项；1004 由服务端在任何变更前返回，集中进入第二次确认。 */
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

/** 从分组移除资源 */
async function handleRemoveFromGroup(resource: Resource) {
  try {
    await groupStore.removeResource(state.value.currentGroupId, resource.id)
    ElMessage.success('已从分组移除')
    resourceStore.fetchResources(props.type)
  } catch (e: any) {
    ElMessage.error(e?.message || '移除失败')
  }
}

/** 单个资源部署 */
function handleDeploy(resource: Resource) {
  deployResources.value = [resource]
  deployGroupId.value = undefined
  deployDialogVisible.value = true
}

/** 批量部署(从 BatchBar 触发，选择集可跨分页和筛选) */
async function handleBatchDeploy() {
  const ids = Array.from(selectionStore.selectedIdsForType(props.type))
  if (ids.length === 0) return
  const groupId = state.value.currentGroupId
  try {
    const selected = await Promise.all(ids.map((id) => getResource(id)))
    deployResources.value = selected
    deployGroupId.value = groupId === '0' ? undefined : groupId
    deployDialogVisible.value = true
  } catch (e: any) {
    ElMessage.error(e?.message || '加载选中资源失败，请重试')
  }
}

// keep-alive 下每次激活都刷新当前类型：preset 模块可能在别处改动了关联关系
// (preset_links)、分组、删除等，懒加载会导致切回来时数据陈旧。
onActivated(() => resourceStore.fetchResources(props.type))
</script>

<template>
  <div class="p-6 bg-neutral-50 dark:bg-gray-900 min-h-full flex flex-col gap-4">
    <!-- 顶部工具栏：搜索 + 新建 + 视图切换 -->
    <div class="flex items-center justify-between gap-4 flex-wrap">
      <div class="flex items-center gap-3">
        <el-checkbox
          :model-value="isAllSelected"
          :indeterminate="isIndeterminate"
          @change="handleSelectAll"
          >全选</el-checkbox
        >
        <el-checkbox
          v-if="state.currentGroupId === '0'"
          :model-value="state.ungroupedOnly"
          class="ml-1"
          @change="handleUngroupedChange"
          >未分组</el-checkbox
        >
        <!-- 筛选分组（仅「全部」下）：多选下拉，含全选 -->
        <el-popover
          v-if="state.currentGroupId === '0'"
          v-model:visible="filterPopoverVisible"
          placement="bottom-start"
          :width="220"
          trigger="click"
        >
          <template #reference>
            <el-button size="small" :type="filterGroupIds.length > 0 ? 'primary' : 'default'">
              筛选分组{{ filterGroupIds.length > 0 ? ` (${filterGroupIds.length})` : '' }}
            </el-button>
          </template>
          <div class="flex flex-col gap-1">
            <div class="flex items-center justify-between pb-1.5 mb-1 border-b border-gray-200 dark:border-gray-700">
              <el-checkbox
                :model-value="isAllGroupsChecked"
                :indeterminate="isGroupsIndeterminate"
                :disabled="groupStore.groups.length === 0"
                @change="handleToggleAllGroups"
              >全选</el-checkbox>
              <button
                v-if="filterGroupIds.length > 0"
                class="text-xs text-gray-400 hover:text-gray-600 dark:hover:text-gray-200"
                @click="handleClearFilter"
              >清除</button>
            </div>
            <div class="max-h-60 overflow-y-auto flex flex-col gap-0.5">
              <el-checkbox
                v-for="g in groupStore.groups"
                :key="g.id"
                :model-value="filterGroupIds.includes(g.id)"
                @change="(val: any) => handleToggleGroup(g.id, !!val)"
              >
                <span class="inline-flex items-center gap-1.5">
                  <span
                    v-if="g.color"
                    class="w-2 h-2 rounded-full flex-shrink-0"
                    :style="{ backgroundColor: g.color }"
                  ></span>
                  <span class="truncate">{{ g.name }}</span>
                </span>
              </el-checkbox>
              <p v-if="groupStore.groups.length === 0" class="text-xs text-gray-400 py-2 text-center">
                暂无分组
              </p>
            </div>
          </div>
        </el-popover>
        <el-input
          v-model="searchInput"
          placeholder="搜索资源..."
          clearable
          prefix-icon="Search"
          class="max-w-xs"
        />
        <el-button type="primary" @click="handleCreate">新建</el-button>
        <el-button v-if="canImport" @click="handleImportClick">导入</el-button>
        <input
          v-if="canImport"
          ref="importInputRef"
          type="file"
          class="hidden"
          multiple
          webkitdirectory
          directory
          @change="handleImportFilesChange"
        />
      </div>
      <div class="flex items-center gap-1">
        <el-button
          :type="uiStore.viewMode === 'grid' ? 'primary' : 'default'"
          text
          @click="uiStore.setViewMode('grid')"
          aria-label="网格视图"
        >
          <svg xmlns="http://www.w3.org/2000/svg" class="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <rect x="3" y="3" width="7" height="7" rx="1" />
            <rect x="14" y="3" width="7" height="7" rx="1" />
            <rect x="3" y="14" width="7" height="7" rx="1" />
            <rect x="14" y="14" width="7" height="7" rx="1" />
          </svg>
        </el-button>
        <el-button
          :type="uiStore.viewMode === 'list' ? 'primary' : 'default'"
          text
          @click="uiStore.setViewMode('list')"
          aria-label="列表视图"
        >
          <svg xmlns="http://www.w3.org/2000/svg" class="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <line x1="4" y1="6" x2="20" y2="6" />
            <line x1="4" y1="12" x2="20" y2="12" />
            <line x1="4" y1="18" x2="20" y2="18" />
          </svg>
        </el-button>
      </div>
    </div>

    <!-- 分组说明（仅进入具体分组时显示，可编辑，多行） -->
    <GroupDescription v-if="state.currentGroupId !== '0'" :group-id="state.currentGroupId" />

    <!-- 内容区：加载 / 空状态 / 列表 -->
    <div v-if="state.loading" class="flex-1 flex items-center justify-center">
      <el-icon class="is-loading text-2xl text-gray-400"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M12 2a10 10 0 100 20 10 10 0 000-20zm0 18a8 8 0 110-16 8 8 0 010 16z" opacity=".3"/><path d="M12 2a10 10 0 0110 10h-2a8 8 0 00-8-8V2z"/></svg></el-icon>
    </div>
    <template v-else-if="state.resources.length === 0">
      <EmptyState @click="handleCreate" />
    </template>
    <template v-else>
      <ResourceGrid
        v-if="uiStore.viewMode === 'grid'"
        @edit="handleEdit"
        @edit-content="handleEditContent"
        @deploy="handleDeploy"
        @delete="handleDelete"
        @remove-from-group="handleRemoveFromGroup"
        @view-links="handleViewLinks"
      />
      <ResourceList
        v-else
        @edit="handleEdit"
        @edit-content="handleEditContent"
        @deploy="handleDeploy"
        @delete="handleDelete"
        @remove-from-group="handleRemoveFromGroup"
        @view-links="handleViewLinks"
      />
      <div class="flex justify-center mt-4">
        <el-pagination
          :current-page="state.page"
          :page-size="resourceStore.pageSize"
          :total="state.total"
          layout="prev, pager, next"
          @current-change="handlePageChange"
        />
      </div>
    </template>

    <!-- 批量操作栏 -->
    <BatchBar :type="props.type" @batch-deploy="handleBatchDeploy" @batch-delete="handleBatchDelete" />

    <!-- 资源表单对话框 -->
    <ResourceForm
      v-model:visible="formVisible"
      :mode="formMode"
      :type="props.type"
      :current-group-id="state.currentGroupId"
      :resource="formResource"
      @success="handleRefresh"
    />

    <!-- 编辑器抽屉 -->
    <EditorDrawer
      v-model:visible="editorVisible"
      :resource-id="editorResourceId"
      @saved="handleRefresh"
    />

    <!-- 部署对话框 -->
    <DeployDialog
      v-model:visible="deployDialogVisible"
      :resources="deployResources"
      :group-id="deployGroupId"
    />

    <!-- Skill 导入对话框 -->
    <ImportSkillDialog
      v-if="props.type === 'skill'"
      v-model:visible="importSkillVisible"
      :files="importFiles"
      :root-dir-name="importRootName"
      :group-id="state.currentGroupId"
      @success="handleImportSuccess"
    />

    <!-- MdConfig 导入对话框 -->
    <ImportAgentDialog
      v-if="props.type === 'mdconfig'"
      v-model:visible="importAgentVisible"
      :files="importFiles"
      :root-dir-name="importRootName"
      :group-id="state.currentGroupId"
      @success="handleImportSuccess"
    />

    <!-- 两阶段确认：普通名单 → 仅已部署项的可勾选名单。 -->
    <el-dialog
      v-model="deleteDialogVisible"
      :title="deleteStage === 'initial' ? '确认删除' : '资源存在关联部署，需确认删除'"
      width="560px"
      class="resource-delete-dialog"
      :close-on-click-modal="false"
      :close-on-press-escape="!deleting"
      :show-close="!deleting"
    >
      <el-alert type="warning" :closable="false" show-icon class="mb-4">
        <template #title>{{ deleteStage === 'initial' ? '将永久删除以下资源及内容' : '以下资源已部署，请勾选需要删除的项' }}</template>
        <template v-if="deleteStage === 'initial'">如被 Preset 关联，将解除关联；已部署的资源会在下一步集中确认。此操作不可恢复。</template>
        <template v-else>删除勾选项将撤销其相关部署，并解除 Preset 关联；未勾选项将保留。</template>
      </el-alert>
      <div v-if="deleteStage === 'deployed'" class="flex items-center justify-between mb-2">
        <el-checkbox
          :model-value="deleteAllChecked"
          :indeterminate="deleteIndeterminate"
          :disabled="deleting"
          @change="toggleDeleteAll"
        >全选</el-checkbox>
        <span class="text-sm text-gray-500 dark:text-gray-400" aria-live="polite">
          已选 {{ deleteCheckedIds.length }} / {{ deleteCandidates.length }} 项
        </span>
      </div>
      <div class="max-h-[45vh] overflow-y-auto border border-gray-200 dark:border-gray-700 rounded p-3">
        <ul v-if="deleteStage === 'initial'" class="list-disc pl-5 space-y-2" aria-label="待删除资源">
          <li v-for="resource in deleteCandidates" :key="resource.id" class="break-all">
            {{ resource.name }}
            <p v-if="deleteErrors[resource.id]" role="alert" class="text-sm text-red-600 dark:text-red-400">
              {{ deleteErrors[resource.id] }}
            </p>
          </li>
        </ul>
        <el-checkbox-group v-else v-model="deleteCheckedIds" :disabled="deleting" aria-label="已部署的待删除资源">
          <div v-for="resource in deleteCandidates" :key="resource.id" class="py-1">
            <el-checkbox :label="resource.id" class="!h-auto max-w-full">
              <span class="whitespace-normal break-all">{{ resource.name }}</span>
            </el-checkbox>
            <p v-if="deleteErrors[resource.id]" role="alert" class="pl-6 text-sm text-red-600 dark:text-red-400">
              {{ deleteErrors[resource.id] }}
            </p>
          </div>
        </el-checkbox-group>
      </div>
      <template #footer>
        <el-button :disabled="deleting" @click="closeDeleteDialog">取消</el-button>
        <el-button type="danger" :loading="deleting" :disabled="deleteStage === 'deployed' && deleteCheckedIds.length === 0" @click="confirmDelete">
          确定删除
        </el-button>
      </template>
    </el-dialog>

    <!-- 查看关联对话框 -->
    <ResourceLinksDialog
      v-model:visible="linksDialogVisible"
      :resource="linksResource"
      @unlinked="handleUnlinked"
    />
  </div>
</template>
