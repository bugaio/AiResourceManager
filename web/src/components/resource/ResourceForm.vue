<script setup lang="ts">
import { ref, watch, reactive } from 'vue'
import { ElMessage } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'
import GroupSelect from '@/components/common/GroupSelect.vue'
import { useUiStore } from '@/stores/ui'
import { useGroupStore } from '@/stores/group'
import { createResource, updateResource } from '@/api/resource'
import { createGroup } from '@/api/group'
import type { Resource, ResourceType } from '@/types/resource'

/** 资源创建/编辑表单对话框 */
const props = defineProps<{
  visible: boolean
  mode: 'create' | 'edit'
  type: ResourceType
  currentGroupId: string
  folderGroupIds?: string[]
  folderScopeActive?: boolean
  resource?: Resource
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const uiStore = useUiStore()
const groupStore = useGroupStore()

// 表单引用
const formRef = ref<FormInstance>()
// 提交中状态
const submitting = ref(false)
const formType = ref<ResourceType>(props.type)
const lockedGroupId = ref('')
const draftGroups = ref<{ id: string; name: string }[]>([])
// ponytail: 保留已完成的创建步骤，关联失败后在本弹窗重试不会重复创建。
const createdResource = ref<Resource>()
const linkedGroupIds = new Set<string>()

// 表单数据
const form = reactive({
  name: '',
  description: '',
  groupIds: [] as string[],
})

// 表单验证规则
const rules: FormRules = {
  name: [{ required: true, message: '请输入资源名称', trigger: 'blur' }],
}

/** 对话框打开时初始化表单 */
watch(() => props.visible, (val) => {
  draftGroups.value = []
  createdResource.value = undefined
  linkedGroupIds.clear()
  if (val) {
    formType.value = props.type
    lockedGroupId.value = props.mode === 'create' && props.currentGroupId !== '0' ? props.currentGroupId : ''
    if (props.mode === 'edit' && props.resource) {
      form.name = props.resource.name
      form.description = props.resource.description || ''
      form.groupIds = []
    } else {
      form.name = ''
      form.description = ''
      form.groupIds = lockedGroupId.value ? [lockedGroupId.value] : []
    }
    formRef.value?.clearValidate()
  }
})

function addDraftGroup(name: string) {
  if (submitting.value) return
  const id = `draft:${crypto.randomUUID()}`
  draftGroups.value.push({ id, name })
  form.groupIds.push(id)
}

/** 提交表单 */
async function handleSubmit() {
  if (!props.visible || !formRef.value || submitting.value) return
  submitting.value = true
  try {
    const valid = await formRef.value.validate().catch(() => false)
    if (!valid) return
    if (props.mode === 'create') {
      if (props.folderScopeActive && !form.groupIds.some((id) => props.folderGroupIds?.includes(id))) {
        ElMessage.warning('请至少选择一个当前文件夹内的分组')
        return
      }
      const data = { name: form.name, description: form.description || undefined }
      if (!createdResource.value) {
        createdResource.value = await createResource({ type: formType.value, ...data })
      } else {
        await updateResource(createdResource.value.id, data)
      }
      // 只有最终提交时仍勾选的草稿才写入后端，并立即记录其真实 ID 供重试。
      for (const draft of [...draftGroups.value]) {
        if (!form.groupIds.includes(draft.id)) continue
        const group = await createGroup({ name: draft.name, type: formType.value })
        form.groupIds = form.groupIds.map((id) => id === draft.id ? group.id : id)
        draftGroups.value = draftGroups.value.filter((g) => g.id !== draft.id)
        if (uiStore.currentType === formType.value) groupStore.groups.push(group)
      }
      for (const gid of [...linkedGroupIds]) {
        if (form.groupIds.includes(gid)) continue
        await groupStore.removeResource(gid, createdResource.value.id)
        linkedGroupIds.delete(gid)
      }
      for (const gid of form.groupIds) {
        if (linkedGroupIds.has(gid)) continue
        await groupStore.addResources(gid, [createdResource.value.id])
        linkedGroupIds.add(gid)
      }
      await groupStore.fetchGroups()
      ElMessage.success('创建成功')
    } else {
      // 编辑资源
      await updateResource(props.resource!.id, {
        name: form.name,
        description: form.description || undefined,
      })
      ElMessage.success('更新成功')
    }
    emit('success')
    emit('update:visible', false)
  } catch (e: any) {
    ElMessage.error(e.message || '操作失败')
  } finally {
    submitting.value = false
  }
}

/** 关闭对话框 */
function handleClose() {
  if (submitting.value) return
  emit('update:visible', false)
}
</script>

<template>
  <el-dialog
    :model-value="visible"
    :title="mode === 'create' ? '新建资源' : '编辑资源'"
    width="480px"
    :close-on-click-modal="false"
    :close-on-press-escape="!submitting"
    :show-close="!submitting"
    @update:model-value="handleClose"
  >
    <el-form
      ref="formRef"
      :model="form"
      :rules="rules"
      :disabled="submitting"
      label-position="top"
      class="space-y-4"
    >
      <!-- 名称 -->
      <el-form-item label="名称" prop="name">
        <el-input v-model="form.name" placeholder="请输入资源名称" maxlength="100" />
      </el-form-item>

      <!-- 描述 -->
      <el-form-item label="描述" prop="description">
        <el-input
          v-model="form.description"
          type="textarea"
          resize="none"
          :input-style="{ height: '231px' }"
          placeholder="可选,简要描述资源用途"
          maxlength="2000"
        />
      </el-form-item>

      <!-- 分组选择（仅创建时展示） -->
      <el-form-item v-if="mode === 'create'" :label="folderScopeActive ? '导入到分组（可多选）' : '分组（可选）'">
        <template #label="{ label }">
          <span>{{ label }}<span v-if="folderScopeActive" class="ml-1 text-red-500" aria-hidden="true">*</span></span>
        </template>
        <GroupSelect
          v-if="visible"
          v-model="form.groupIds"
          :type="formType"
          :drafts="draftGroups"
          :locked-group-id="lockedGroupId"
          :allowed-group-ids="folderScopeActive ? folderGroupIds : undefined"
          :disabled="submitting"
          @create="addDraftGroup"
        />
      </el-form-item>
    </el-form>

    <template #footer>
      <el-button :disabled="submitting" @click="handleClose">取消</el-button>
      <el-button type="primary" :loading="submitting" @click="handleSubmit">
        {{ mode === 'create' ? '创建' : '保存' }}
      </el-button>
    </template>
  </el-dialog>
</template>
