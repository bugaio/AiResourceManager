<template>
  <div class="flex flex-col gap-1">
    <!-- 全部 -->
    <div
      class="flex items-center px-3 py-2 rounded-md cursor-pointer text-sm transition-colors"
      :class="
        resourceStore.currentGroupId === '0' && !ui.selectedFolder(ui.currentType)
          ? 'bg-blue-100 dark:bg-blue-900/40 text-blue-700 dark:text-blue-300'
          : 'text-gray-700 dark:text-gray-300 hover:bg-gray-100 dark:hover:bg-gray-800'
      "
      @click="ui.setSelectedFolder(ui.currentType, ''); resourceStore.setFolderGroupIds([], undefined, false)"
    >
      全部
      <span
        v-if="groupStore.allCount > 0"
        class="text-xs ml-0.5 text-gray-400 dark:text-gray-500"
      >({{ groupStore.allCount }})</span>
    </div>

    <!-- 分组列表 -->
    <FolderList ref="folderList" :type="ui.currentType" :items="groupStore.groups" @changed="handleFolderChange" @select-folder="handleFolderSelect">
      <template #default="{ item: group }">
        <GroupItem
          :group="group"
          :is-active="resourceStore.currentGroupId === group.id"
          :copying="copyingGroups.has(group.id)"
          @click="ui.setSelectedFolder(ui.currentType, ''); resourceStore.setGroupId(group.id)"
          @rename="handleRename"
          @copy="handleCopy"
          @move="folderList?.openMove(group)"
          @delete="handleDelete"
        />
      </template>
    </FolderList>

    <!-- 加载中 -->
    <div v-if="groupStore.loading" class="text-xs text-gray-400 dark:text-gray-500 px-3 py-1">
      加载中...
    </div>
  </div>

  <CopyContainerDialog v-model="showCopyDialog" :source="copyTarget" :copy="confirmCopy" />

  <!-- 重命名对话框 -->
  <el-dialog v-model="showRenameDialog" title="重命名分组" width="360px">
    <el-input v-model="renameValue" placeholder="输入新名称" @keyup.enter="confirmRename" />
    <template #footer>
      <el-button @click="showRenameDialog = false">取消</el-button>
      <el-button type="primary" :disabled="!renameValue.trim()" @click="confirmRename"
        >确定</el-button
      >
    </template>
  </el-dialog>

  <ResourceDeleteDialog ref="deleteDialog" :type="ui.currentType" />
</template>

<script setup lang="ts">
/** 分组列表组件 - 显示全部 + 各分组项，管理重命名/删除 */
import { ref, watch, onMounted, computed } from "vue";
import ResourceDeleteDialog from '@/components/resource/ResourceDeleteDialog.vue';
import CopyContainerDialog from '@/components/common/CopyContainerDialog.vue';
import { ElMessage } from "element-plus";
import { useGroupStore } from "@/stores/group";
import { useResourceStore } from "@/stores/resource";
import GroupItem from "./GroupItem.vue";
import FolderList from "./FolderList.vue";
import { useUiStore } from "@/stores/ui";
import { useDeployStore } from "@/stores/deploy";
import type { Group } from "@/types/group";

const groupStore = useGroupStore();
const resourceStore = useResourceStore();
const ui = useUiStore();
const folderList = ref<{ openCreate(): void; openMove(group: Group): void }>();
const visibleGroups = computed(() => {
  const folderId = ui.selectedFolder(ui.currentType)
  return folderId ? groupStore.groups.filter((group) => group.folder_id === folderId) : groupStore.groups
})
function handleFolderSelect(folder: { id: string }) {
  ui.setSelectedFolder(ui.currentType, folder.id)
  resourceStore.setFolderGroupIds(visibleGroups.value.filter((group) => group.folder_id === folder.id).map((group) => group.id), undefined, true)
}
async function restoreSelectedFolder() {
  const folderId = ui.selectedFolder(ui.currentType)
  if (!folderId) return
  await groupStore.fetchGroups()
  resourceStore.setFolderGroupIds(groupStore.groups.filter((group) => group.folder_id === folderId).map((group) => group.id), undefined, true)
}
defineExpose({ createFolder: () => folderList.value?.openCreate() });
async function handleFolderChange() {
  await groupStore.fetchGroups();
  if (resourceStore.currentGroupId !== '0' && !groupStore.groups.some((g) => g.id === resourceStore.currentGroupId)) resourceStore.setGroupId('0');
  useDeployStore().fetchTargets();
}

// 重命名对话框
const showRenameDialog = ref(false);
const renameTarget = ref<Group | null>(null);
const renameValue = ref("");

// 删除确认
const deleteDialog = ref<InstanceType<typeof ResourceDeleteDialog>>();

const copyingGroups = ref<Set<string>>(new Set());

const showCopyDialog = ref(false);
const copyTarget = ref<Group | null>(null);
watch(() => ui.currentType, () => { showCopyDialog.value = false; copyTarget.value = null; restoreSelectedFolder() });
function handleCopy(group: Group) {
  if (copyingGroups.value.has(group.id)) return;
  copyTarget.value = group;
  showCopyDialog.value = true;
}
async function confirmCopy(data: { name: string; resource_ids: string[] }) {
  const group = copyTarget.value;
  if (!group || copyingGroups.value.has(group.id)) return;
  copyingGroups.value.add(group.id);
  try {
    const copied = await groupStore.copyGroup(group.id, data);
    ElMessage.success(`已复制为「${copied.name}」`);
  } finally {
    copyingGroups.value.delete(group.id);
  }
}

/** 打开重命名对话框 */
function handleRename(group: Group) {
  renameTarget.value = group;
  renameValue.value = group.name;
  showRenameDialog.value = true;
}

/** 确认重命名 */
async function confirmRename() {
  if (!renameTarget.value) return;
  const name = renameValue.value.trim();
  if (!name || name === renameTarget.value.name) {
    showRenameDialog.value = false;
    return;
  }
  try {
    await groupStore.updateGroup(renameTarget.value.id, { name });
    ElMessage.success("重命名成功");
  } catch (e: any) {
    ElMessage.error(e?.message || "重命名失败");
  }
  showRenameDialog.value = false;
}

/** 四种资源类型共享同一删除流程。 */
function handleDelete(group: Group) {
  deleteDialog.value?.openGroup(group);
}

onMounted(() => {
  groupStore.fetchGroups();
});
</script>
