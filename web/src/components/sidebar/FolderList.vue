<script setup lang="ts" generic="T extends { id: string; name: string; folder_id?: string; sort_order?: number }">
import { computed, ref, watch, onBeforeUnmount } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as api from '@/api/groupFolder'
import type { FolderType, GroupFolder, FolderOrderItem } from '@/api/groupFolder'
import { useUiStore } from '@/stores/ui'

const props = defineProps<{ type: FolderType; items: T[] }>()
const emit = defineEmits<{ changed: []; selectFolder: [folder: GroupFolder] }>()
const ui = useUiStore()
const folders = ref<GroupFolder[]>([])
const folderIDs = computed(() => new Set(folders.value.map((folder) => folder.id)))
const rootItems = computed(() => props.items.filter((item) => !item.folder_id || !folderIDs.value.has(item.folder_id)))
type Entry = FolderOrderItem & { sort_order?: number; item?: T; folder?: GroupFolder }
function compareEntries(a: Entry, b: Entry) {
  return (a.sort_order || 0) - (b.sort_order || 0) || `${a.kind}:${a.id}`.localeCompare(`${b.kind}:${b.id}`)
}
const rootEntries = computed<Entry[]>(() => [
  ...rootItems.value.map((item): Entry => ({ kind: 'item', id: item.id, sort_order: item.sort_order, item })),
  ...folders.value.map((folder): Entry => ({ kind: 'folder', id: folder.id, sort_order: folder.sort_order, folder })),
].sort(compareEntries))
function childEntries(parent: string): Entry[] {
  return props.items.filter((item) => item.folder_id === parent)
    .map((item): Entry => ({ kind: 'item', id: item.id, sort_order: item.sort_order, item })).sort(compareEntries)
}
function siblings(parent: string): Entry[] { return parent ? childEntries(parent) : rootEntries.value }
const sorting = ref(false)
const dragged = ref<{ type: FolderType; parent: string; kind: 'item' | 'folder'; id: string } | null>(null)
const dropLine = ref('')
let orderVersion = 0
let mounted = true
function entryKey(parent: string, entry: FolderOrderItem) { return `${parent}:${entry.kind}:${entry.id}` }
function clearDrag() { dragged.value = null; dropLine.value = '' }
function startDrag(event: DragEvent, parent: string, entry: FolderOrderItem) {
  if (sorting.value || !event.dataTransfer) { event.preventDefault(); return }
  dragged.value = { type: props.type, parent, kind: entry.kind, id: entry.id }
  event.dataTransfer.effectAllowed = 'move'
  event.dataTransfer.setData('text/plain', JSON.stringify(dragged.value))
  const row = (event.currentTarget as HTMLElement).closest('[data-sort-row]')
  if (row) event.dataTransfer.setDragImage(row, 12, 12)
}
function allowDrop(event: DragEvent, parent: string, entry: FolderOrderItem) {
  const source = dragged.value
  if (sorting.value || !source || source.type !== props.type || source.parent !== parent) { dropLine.value = ''; return }
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  dropLine.value = `${entryKey(parent, entry)}:${event.clientY > rect.top + rect.height / 2 ? 'after' : 'before'}`
}
async function persistOrder(parent: string, entries: FolderOrderItem[]) {
  if (sorting.value) return
  sorting.value = true
  const type = props.type
  const version = ++orderVersion
  try {
    await api.saveFolderOrder(type, parent, entries.map(({ kind, id }) => ({ kind, id })))
  } catch (e: any) {
    if (mounted && version === orderVersion && type === props.type) ElMessage.error(e?.message || '排序失败，请重试')
  } finally {
    if (mounted && version === orderVersion && type === props.type) {
      await fetchFolders()
      if (mounted && version === orderVersion && type === props.type) {
        emit('changed')
        sorting.value = false
      }
    }
  }
}
async function dropEntry(event: DragEvent, parent: string, target: FolderOrderItem) {
  const source = dragged.value
  if (sorting.value || !source || source.type !== props.type || source.parent !== parent) { clearDrag(); return }
  event.preventDefault()
  const list = [...siblings(parent)]
  const from = list.findIndex((item) => item.kind === source.kind && item.id === source.id)
  const targetIndex = list.findIndex((item) => item.kind === target.kind && item.id === target.id)
  const after = dropLine.value.endsWith(':after')
  clearDrag()
  if (from < 0 || targetIndex < 0 || from === targetIndex) return
  const [item] = list.splice(from, 1)
  const insert = list.findIndex((item) => item.kind === target.kind && item.id === target.id) + (after ? 1 : 0)
  list.splice(insert, 0, item)
  await persistOrder(parent, list)
}
async function keyboardMove(event: KeyboardEvent, parent: string, entry: FolderOrderItem) {
  if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return
  event.preventDefault()
  if (sorting.value) return
  const list = [...siblings(parent)]
  const index = list.findIndex((item) => item.id === entry.id && item.kind === entry.kind)
  const next = index + (event.key === 'ArrowUp' ? -1 : 1)
  if (index < 0 || next < 0 || next >= list.length) return
  ;[list[index], list[next]] = [list[next], list[index]]
  await persistOrder(parent, list)
}
onBeforeUnmount(() => { mounted = false; orderVersion++; clearDrag() })
let fetchVersion = 0
async function fetchFolders() {
  const type = props.type
  const version = ++fetchVersion
  try {
    const list = await api.listFolders(type)
    if (version === fetchVersion && type === props.type) folders.value = list || []
  } catch (e: any) {
    if (version === fetchVersion) ElMessage.error(e?.message || '加载文件夹失败')
  }
}

const nameVisible = ref(false)
const namingFolder = ref<GroupFolder | null>(null)
const name = ref('')
const savingName = ref(false)
function openCreate() {
  namingFolder.value = null
  name.value = ''
  nameVisible.value = true
}
async function saveName() {
  if (!name.value.trim() || savingName.value) return
  const type = props.type
  savingName.value = true
  try {
    if (namingFolder.value) await api.renameFolder(namingFolder.value.id, name.value.trim())
    else await api.createFolder(name.value.trim(), type)
    nameVisible.value = false
    await fetchFolders()
    ElMessage.success('文件夹已保存')
  } catch (e: any) { ElMessage.error(e?.message || '保存失败') }
  finally { savingName.value = false }
}

const selectVisible = ref(false)
const movingItem = ref<{ id: string; name: string; folder_id?: string } | null>(null)
const releasingFolder = ref<GroupFolder | null>(null)
const destination = ref('')
const moving = ref(false)
const destinations = computed(() => folders.value.filter((folder) => folder.id !== releasingFolder.value?.id))
function openMove(item: T) {
  movingItem.value = item
  releasingFolder.value = null
  destination.value = item.folder_id || ''
  selectVisible.value = true
}
async function confirmMove() {
  if (moving.value) return
  const type = props.type
  moving.value = true
  try {
    if (releasingFolder.value) await api.releaseFolder(releasingFolder.value.id, destination.value)
    else if (movingItem.value) await api.moveToFolder(type, movingItem.value.id, destination.value)
    selectVisible.value = false
    await fetchFolders()
    emit('changed')
    ElMessage.success(releasingFolder.value ? '已释放分组并删除文件夹' : '已移动分组')
  } catch (e: any) { ElMessage.error(e?.message || '移动失败') }
  finally { moving.value = false }
}
const deletingFolders = ref(new Set<string>())
async function confirmDeleteFolder(folder: GroupFolder) {
  if (deletingFolders.value.has(folder.id)) return
  deletingFolders.value.add(folder.id)
  let attempted = false
  try {
    try {
      await ElMessageBox.confirm(`确定删除文件夹「${folder.name}」吗？`, '删除文件夹', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' })
    } catch { return }
    const preview = await api.folderDeletePreview(folder.id)
    if (preview.groups.length > 0) {
      const consequences = preview.folder.type === 'preset'
        ? '会撤销这些 Preset 的全部部署、删除私有资源，并解除全局资源关联；全局资源保留。'
        : '组内资源保留，分组关联会移除，追踪部署会撤销；非追踪部署保留。'
      try {
        await ElMessageBox.confirm(`这个文件夹有内容：共 ${preview.groups.length} 个${preview.folder.type === 'preset' ? ' Preset' : '分组'}。是否真的删除文件夹及内部全部分组？\n\n${consequences}`, '非空文件夹删除确认', { type: 'warning', confirmButtonText: '确认删除全部', cancelButtonText: '取消' })
      } catch { return }
    }
    attempted = true
    await api.deleteFolder(folder.id, preview.groups.map((group) => group.id))
    ElMessage.success('文件夹及内部组已删除')
  } catch (e: any) { ElMessage.error(e?.message || '删除失败') }
  finally {
    if (attempted) { await fetchFolders(); emit('changed') }
    deletingFolders.value.delete(folder.id)
  }
}
async function handleCommand(command: string, folder: GroupFolder) {
  if (command === 'rename') {
    namingFolder.value = folder
    name.value = folder.name
    nameVisible.value = true
  } else if (command === 'release') {
    movingItem.value = null
    releasingFolder.value = folder
    destination.value = ''
    selectVisible.value = true
  } else if (command === 'delete') {
    await confirmDeleteFolder(folder)
  }
}
watch(() => props.type, () => {
  orderVersion++
  sorting.value = false
  clearDrag()
  folders.value = []
  nameVisible.value = false
  selectVisible.value = false
  fetchFolders()
}, { immediate: true })
defineExpose({ openCreate, openMove })
</script>

<template>
  <div class="sidebar-sort-list" :aria-busy="sorting">
    <div v-for="entry in rootEntries" :key="`${entry.kind}:${entry.id}`" class="folder-section">
      <div data-sort-row class="sidebar-sort-row flex items-center rounded-md text-sm"
        :class="[
          entry.folder && ui.selectedFolder(type) === entry.id
            ? 'bg-blue-100 dark:bg-blue-900/40 text-blue-700 dark:text-blue-300'
            : 'text-gray-700 dark:text-gray-300 hover:bg-gray-100 dark:hover:bg-gray-800',
          { 'sort-before': dropLine === `${entryKey('', entry)}:before`, 'sort-after': dropLine === `${entryKey('', entry)}:after`, 'sort-dragging': dragged?.parent === '' && dragged?.id === entry.id && dragged?.kind === entry.kind },
        ]"
        @dragover.stop="allowDrop($event, '', entry)" @drop.stop="dropEntry($event, '', entry)">
        <button class="sidebar-button sort-handle" :draggable="!sorting" :disabled="sorting" :aria-label="`排序${entry.item?.name || entry.folder?.name}`" title="拖动排序，或用上下方向键调整" @click.stop @keydown.stop="keyboardMove($event, '', entry)" @dragstart.stop="startDrag($event, '', entry)" @dragend.stop="clearDrag">⠿</button>
        <div v-if="entry.item" class="flex-1 min-w-0"><slot :item="entry.item" /></div>
        <template v-else-if="entry.folder">
          <button class="sidebar-button flex items-center gap-1.5 min-w-0 flex-1 py-2 text-left" :aria-current="ui.selectedFolder(type) === entry.id ? 'true' : undefined" @click="emit('selectFolder', entry.folder)">
            <svg aria-hidden="true" class="w-4 h-4 shrink-0 text-amber-500" viewBox="0 0 20 20" fill="currentColor"><path d="M2 5a2 2 0 012-2h4l2 2h6a2 2 0 012 2v8a2 2 0 01-2 2H4a2 2 0 01-2-2V5z" /></svg>
            <span class="truncate">{{ entry.folder.name }}</span>
          </button>
          <button class="sidebar-button folder-toggle" :aria-label="`${ui.isFolderExpanded(type, entry.id) ? '收起' : '展开'}${entry.folder.name}文件夹`" :aria-expanded="ui.isFolderExpanded(type, entry.id)" @click.stop="ui.toggleFolder(type, entry.id)">{{ ui.isFolderExpanded(type, entry.id) ? '▾' : '▸' }}</button>
          <el-dropdown trigger="click" placement="bottom-end" @command="(command: string) => handleCommand(command, entry.folder!)">
            <button class="sidebar-button folder-menu" :aria-label="`${entry.folder.name}文件夹菜单`" @click.stop>···</button>
            <template #dropdown><el-dropdown-menu>
              <el-dropdown-item command="rename">重命名</el-dropdown-item>
              <el-dropdown-item command="release">释放到指定目录</el-dropdown-item>
              <el-dropdown-item command="delete" :disabled="deletingFolders.has(entry.id)" divided>{{ deletingFolders.has(entry.id) ? '处理中...' : '删除' }}</el-dropdown-item>
            </el-dropdown-menu></template>
          </el-dropdown>
        </template>
      </div>
      <div v-if="entry.folder && ui.isFolderExpanded(type, entry.id)" class="ml-3 border-l border-gray-200 dark:border-gray-700 pl-1">
        <div v-for="child in childEntries(entry.id)" :key="child.id" data-sort-row class="sidebar-sort-row flex items-center rounded-md hover:bg-gray-100 dark:hover:bg-gray-800"
          :class="{ 'sort-before': dropLine === `${entryKey(entry.id, child)}:before`, 'sort-after': dropLine === `${entryKey(entry.id, child)}:after`, 'sort-dragging': dragged?.parent === entry.id && dragged?.id === child.id }"
          @dragover.stop="allowDrop($event, entry.id, child)" @drop.stop="dropEntry($event, entry.id, child)">
          <button class="sidebar-button sort-handle" :draggable="!sorting" :disabled="sorting" :aria-label="`排序${child.item?.name}`" title="拖动排序，或用上下方向键调整" @click.stop @keydown.stop="keyboardMove($event, entry.id, child)" @dragstart.stop="startDrag($event, entry.id, child)" @dragend.stop="clearDrag">⠿</button>
          <div v-if="child.item" class="flex-1 min-w-0"><slot :item="child.item" /></div>
        </div>
        <div v-if="!childEntries(entry.id).length" class="px-3 py-2 text-xs text-gray-400">空文件夹</div>
      </div>
    </div>
  </div>

  <el-dialog v-model="nameVisible" :title="namingFolder ? '重命名文件夹' : '新建文件夹'" width="360px">
    <el-input v-model="name" placeholder="文件夹名称" @keyup.enter="saveName" />
    <template #footer>
      <el-button @click="nameVisible = false">取消</el-button>
      <el-button type="primary" :loading="savingName" :disabled="!name.trim()" @click="saveName">确定</el-button>
    </template>
  </el-dialog>
  <el-dialog v-model="selectVisible" :title="releasingFolder ? '释放到指定目录' : '移动分组'" width="380px">
    <p class="mb-3 text-sm">{{ releasingFolder ? `将「${releasingFolder.name}」内全部分组移到所选目录，并删除该文件夹。` : `移动「${movingItem?.name}」到：` }}</p>
    <el-select v-model="destination" class="w-full" aria-label="目标目录">
      <el-option label="根目录" value="" />
      <el-option v-for="folder in destinations" :key="folder.id" :label="folder.name" :value="folder.id" />
    </el-select>
    <template #footer>
      <el-button @click="selectVisible = false">取消</el-button>
      <el-button type="primary" :loading="moving" @click="confirmMove">确定</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.sidebar-sort-row { position: relative; }
.sort-handle { width: 18px; padding: 6px 0; flex: 0 0 18px; color: #9ca3af; cursor: grab; line-height: 1; }
.sort-handle:active { cursor: grabbing; }
.folder-menu { width: 28px; padding: 6px 0; color: #9ca3af; }
.folder-toggle { width: 32px; height: 32px; flex: 0 0 32px; color: #6b7280; font-size: 16px; }
.sort-before::before, .sort-after::after { content: ''; position: absolute; height: 2px; left: 0; right: 0; background: #3b82f6; pointer-events: none; z-index: 1; }
.sort-before::before { top: 0; }
.sort-after::after { bottom: 0; }
.sort-dragging { opacity: .45; }
</style>
