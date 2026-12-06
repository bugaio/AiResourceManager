<script setup lang="ts">
/** 内层仅返回草稿，外层确认后才创建或复制。 */
import { computed, reactive, ref, watch } from 'vue'
import type { FormInstance, FormRules } from 'element-plus'
import { listPresets, listPresetResources } from '@/api/preset'
import type { LocalImportDraft, Resource, ResourceType } from '@/types/resource'
import ImportSkillDialog from '@/components/resource/ImportSkillDialog.vue'
import ImportAgentDialog from '@/components/resource/ImportAgentDialog.vue'

const props = defineProps<{
  visible: boolean
  type: ResourceType
  presetID: string
  excludedSourceIds: string[]
  existingNames: string[]
}>()

type Source = Resource & { sourcePresetName: string; copyState?: 'copied' | 'legacy-name' }

function copySourceKey(resource: Resource): string {
  try {
    const source = JSON.parse(resource.metadata || '{}')?.preset_copy_source
    return typeof source?.preset_id === 'string' && typeof source?.resource_id === 'string'
      ? `${source.preset_id}\0${source.resource_id}` : ''
  } catch {
    return ''
  }
}
const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'save', payload: { type: ResourceType; name: string; description: string }): void
  (e: 'copy', resources: Source[]): void
  (e: 'import', drafts: LocalImportDraft[]): void
}>()
const dialogVisible = computed({
  get: () => props.visible,
  set: (val) => emit('update:visible', val),
})
const formRef = ref<FormInstance>()
const form = reactive({ name: '', description: '' })
const mode = ref('new')
const directoryInput = ref<HTMLInputElement>()
const importFiles = ref<File[]>([])
const importRoot = ref('')
const importVisible = ref(false)
const canImport = computed(() => props.type === 'skill' || props.type === 'mdconfig')

function chooseDirectory() {
  if (!directoryInput.value) return
  directoryInput.value.value = ''
  directoryInput.value.click()
}
function handleDirectoryChange(event: Event) {
  if (!props.visible || mode.value !== 'local' || !canImport.value) return
  const files = Array.from((event.target as HTMLInputElement).files || [])
  if (files.length === 0) return
  importFiles.value = files
  importRoot.value = files[0].webkitRelativePath.split('/')[0] || ''
  importVisible.value = true
}
function handleImportSelected(drafts: LocalImportDraft[]) {
  if (!props.visible || mode.value !== 'local') return
  emit('import', drafts.filter(d => d.type === props.type))
  emit('update:visible', false)
}
watch(mode, () => {
  importVisible.value = false
  importFiles.value = []
})
const search = ref('')
const sources = ref<Source[]>([])
const checked = ref<Set<string>>(new Set())
const loading = ref(false)
const loadError = ref('')
const TYPE_LABEL: Record<ResourceType, string> = {
  skill: 'Skill', mdconfig: 'MdConfig', config: 'Config', prompt: 'Prompt',
}
const rules: FormRules = {
  name: [{ required: true, whitespace: true, message: '请输入名称', trigger: 'blur' }],
}
const visibleSources = computed(() => sources.value.filter((r) =>
  r.name.toLocaleLowerCase().includes(search.value.trim().toLocaleLowerCase()),
))
const expandedPresets = ref<string[]>([])
const sourceGroups = computed(() => {
  const groups = new Map<string, { id: string; name: string; resources: Source[] }>()
  for (const resource of visibleSources.value) {
    const id = resource.owner_preset_id!
    if (!groups.has(id)) groups.set(id, { id, name: resource.sourcePresetName, resources: [] })
    groups.get(id)!.resources.push(resource)
  }
  return [...groups.values()].map((group) => {
    const selectable = group.resources.filter((r) => !r.copyState && !props.excludedSourceIds.includes(r.id))
    const selectedCount = selectable.filter((r) => checked.value.has(r.id)).length
    return {
      ...group, selectable, selectedCount,
      allChecked: selectable.length > 0 && selectedCount === selectable.length,
      indeterminate: selectedCount > 0 && selectedCount < selectable.length,
    }
  })
})

let requestSeq = 0
async function loadSources() {
  const seq = ++requestSeq
  const type = props.type
  const presetID = props.presetID
  loading.value = true
  loadError.value = ''
  try {
    const [presets, targetResources] = await Promise.all([listPresets(), listPresetResources(presetID)])
    const targetPrivates = targetResources.filter((r) => r.owner_preset_id === presetID)
    const copiedKeys = new Set(targetPrivates.map(copySourceKey).filter(Boolean))
    // ponytail: 旧资源只按现有唯一名称标记为占用，不推断或回填历史来源。
    const legacyNames = new Set(targetPrivates.filter((r) => !copySourceKey(r)).map((r) => `${r.type}\0${r.name}`))
    const groups = await Promise.all(presets.filter((p) => p.id !== presetID).map(async (p) =>
      (await listPresetResources(p.id))
        .filter((r) => r.type === type && r.owner_preset_id === p.id)
        .map((r): Source => ({
          ...r, sourcePresetName: p.name,
          copyState: copiedKeys.has(`${p.id}\0${r.id}`) ? 'copied'
            : legacyNames.has(`${r.type}\0${r.name}`) ? 'legacy-name' : undefined,
        })),
    ))
    if (seq === requestSeq) sources.value = groups.flat()
  } catch (e: any) {
    if (seq === requestSeq) {
      sources.value = []
      loadError.value = e?.message || '加载来源资源失败'
    }
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}
watch(() => [props.visible, props.type, props.presetID], () => {
  requestSeq++
  importVisible.value = false
  importFiles.value = []
  importRoot.value = ''
  if (!props.visible) return
  form.name = ''
  form.description = ''
  mode.value = 'new'
  search.value = ''
  checked.value = new Set()
  expandedPresets.value = []
  sources.value = []
  loadSources()
}, { immediate: true })

function toggleSource(id: string) {
  if (props.excludedSourceIds.includes(id) || sources.value.some((r) => r.id === id && r.copyState)) return
  const next = new Set(checked.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  checked.value = next
}
function toggleAll(resources: Source[]) {
  const selectable = resources.filter((r) => !r.copyState && !props.excludedSourceIds.includes(r.id))
  const next = new Set(checked.value)
  const remove = selectable.every((r) => next.has(r.id))
  for (const r of selectable) {
    if (remove) next.delete(r.id)
    else next.add(r.id)
  }
  checked.value = next
}
function togglePresetExpanded(id: string) {
  expandedPresets.value = expandedPresets.value.includes(id)
    ? expandedPresets.value.filter((expandedId) => expandedId !== id)
    : [...expandedPresets.value, id]
}
async function handleSubmit() {
  if (mode.value === 'local') return
  if (mode.value === 'copy') {
    if (loading.value || loadError.value || checked.value.size === 0) return
    emit('copy', sources.value.filter((r) => checked.value.has(r.id) && !r.copyState && !props.excludedSourceIds.includes(r.id)))
  } else {
    if (!formRef.value) return
    const valid = await formRef.value.validate().catch(() => false)
    if (!valid) return
    emit('save', { type: props.type, name: form.name.trim(), description: form.description.trim() })
  }
  emit('update:visible', false)
}
</script>

<template>
  <el-dialog v-model="dialogVisible" :title="`新增私有 ${TYPE_LABEL[type]}`" class="preset-resource-dialog" width="600px" :close-on-click-modal="false" append-to-body>
    <el-radio-group v-model="mode" class="mb-4">
      <el-radio-button label="new">新建</el-radio-button>
      <el-radio-button label="copy">从其他 Preset 复制</el-radio-button>
      <el-radio-button v-if="canImport" label="local">本地导入</el-radio-button>
    </el-radio-group>
    <el-form v-if="mode === 'new'" ref="formRef" :model="form" :rules="rules" label-position="top">
      <el-form-item label="名称" prop="name">
        <el-input v-model="form.name" placeholder="请输入名称" maxlength="100" />
      </el-form-item>
      <el-form-item label="描述">
        <el-input v-model="form.description" type="textarea" resize="none" :rows="8" placeholder="可选，简要描述资源用途" maxlength="2000" />
      </el-form-item>
    </el-form>
    <div v-else-if="mode === 'local'" class="space-y-4 text-sm text-gray-600 dark:text-gray-300">
      <p v-if="type === 'skill'">选择包含 Skill 子文件夹的目录；每个直接子文件夹需含 SKILL.md，附带文件和嵌套目录将一并导入。</p>
      <p v-else>选择含 Markdown 文件的目录；仅扫描第一层 .md 文件，frontmatter 中必须有 name。</p>
      <p>扫描后可勾选资源；同名私有资源不可重复导入。添加到待选后，仍需在外层确定才会导入。</p>
      <el-button type="primary" @click="chooseDirectory">选择本地目录</el-button>
      <input ref="directoryInput" type="file" webkitdirectory multiple hidden @change="handleDirectoryChange" />
    </div>
    <div v-else>
      <el-input v-model="search" placeholder="搜索资源名称" clearable class="mb-2" />
      <p class="mb-2 text-sm text-gray-600 dark:text-gray-300">展开来源 Preset 选择资源；勾选来源可全选其当前搜索结果。新增已选 {{ checked.size }} 项。</p>
      <div class="h-80 overflow-y-auto border border-gray-200 dark:border-gray-700 dark:bg-gray-900 rounded px-3 py-2">
        <p v-if="loading" class="text-sm text-gray-400">加载中...</p>
        <div v-else-if="loadError" role="alert">
          <p class="text-sm text-red-500">{{ loadError }}</p>
          <el-button size="small" @click="loadSources">重试</el-button>
        </div>
        <template v-else>
          <p v-if="sources.length === 0" class="text-sm text-gray-400">暂无其他 Preset 的私有 {{ TYPE_LABEL[type] }}</p>
          <p v-else-if="visibleSources.length === 0" class="text-sm text-gray-400">没有匹配资源</p>
          <div v-for="group in sourceGroups" :key="group.id" class="border-b border-gray-200 dark:border-gray-700 py-2">
                <div class="flex min-w-0 items-center gap-2">
                  <el-checkbox
                    :model-value="group.allChecked"
                    :indeterminate="group.indeterminate"
                    :disabled="group.selectable.length === 0"
                    :aria-label="`全选来源 ${group.name} 当前搜索结果中的可选资源`"
                    @click.stop
                    @keydown.stop
                    @change="toggleAll(group.resources)"
                  />
                  <button
                    :id="`preset-source-title-${group.id}`"
                    type="button"
                    class="flex flex-1 min-w-0 items-center gap-2 rounded py-2 text-left text-gray-900 dark:bg-gray-800 dark:text-gray-100 dark:hover:bg-gray-700 focus-visible:outline focus-visible:outline-2 focus-visible:outline-blue-500 dark:focus-visible:outline-blue-300"
                    :aria-expanded="expandedPresets.includes(group.id)"
                    :aria-controls="`preset-source-children-${group.id}`"
                    @click="togglePresetExpanded(group.id)"
                  >
                    <span aria-hidden="true">{{ expandedPresets.includes(group.id) ? '▾' : '▸' }}</span>
                    <span class="font-medium truncate" :title="group.name">{{ group.name }}</span>
                    <span class="text-xs text-gray-600 dark:text-gray-300 shrink-0">{{ group.resources.length }} 项 · 新选 {{ group.selectedCount }}/{{ group.selectable.length }}</span>
                    <span v-if="group.selectable.length === 0" class="text-xs font-semibold text-amber-800 dark:text-amber-200 shrink-0">无可选项</span>
                  </button>
                </div>
              <div
                v-show="expandedPresets.includes(group.id)"
                :id="`preset-source-children-${group.id}`"
                role="region"
                :aria-labelledby="`preset-source-title-${group.id}`"
                class="ml-2 border-l-2 border-gray-300 dark:border-gray-500 pl-3 space-y-2"
              >
                <p v-if="group.selectable.length === 0" class="mb-2 text-sm font-medium text-amber-800 dark:text-amber-200">当前搜索范围无可选资源</p>
                <div
                  v-for="r in group.resources" :key="r.id"
                  class="flex items-start gap-2 rounded border px-3 py-2"
                  :class="r.copyState === 'legacy-name'
                    ? 'border-amber-400 bg-amber-50 dark:border-amber-400 dark:bg-amber-950'
                    : r.copyState || excludedSourceIds.includes(r.id)
                      ? 'border-blue-400 bg-blue-50 dark:border-blue-400 dark:bg-blue-950'
                      : 'border-gray-200 dark:border-gray-600 dark:bg-gray-800'"
                >
                  <el-checkbox
                    :model-value="checked.has(r.id) || r.copyState === 'copied' || excludedSourceIds.includes(r.id)"
                    :disabled="!!r.copyState || excludedSourceIds.includes(r.id)"
                    :aria-label="`${r.name}，来源 ${group.name}${r.copyState === 'copied' ? '，已复制，不可取消' : r.copyState === 'legacy-name' ? '，名称冲突，不可选择，历史来源未记录' : excludedSourceIds.includes(r.id) ? '，已在待添加中，请在外层调整' : ''}`"
                    @change="toggleSource(r.id)"
                  />
                  <div class="min-w-0 flex-1">
                    <div class="text-sm font-medium text-gray-900 dark:text-gray-100 break-words">{{ r.name }}</div>
                    <div v-if="r.copyState === 'copied'" class="mt-1 text-xs font-semibold text-blue-800 dark:text-blue-200">已复制 · 不可取消</div>
                    <div v-else-if="r.copyState === 'legacy-name'" class="mt-1 text-xs font-semibold text-amber-900 dark:text-amber-200">不可选择 · 已有同名私有资源（历史来源未记录）</div>
                    <div v-else-if="excludedSourceIds.includes(r.id)" class="mt-1 text-xs font-semibold text-blue-800 dark:text-blue-200">已在待添加中 · 请在外层调整</div>
                    <div v-if="r.description" class="mt-1 text-xs text-gray-600 dark:text-gray-300 break-words">{{ r.description }}</div>
                  </div>
                </div>
              </div>
          </div>
        </template>
      </div>
    </div>
    <template #footer>
      <el-button @click="emit('update:visible', false)">取消</el-button>
      <el-button v-if="mode !== 'local'" type="primary" :disabled="mode === 'copy' && (loading || !!loadError || checked.size === 0)" @click="handleSubmit">
        {{ mode === 'copy' ? `添加到待选（${checked.size}）` : '保存' }}
      </el-button>
    </template>
    <ImportSkillDialog
      v-if="visible && importVisible && type === 'skill'"
      v-model:visible="importVisible"
      :files="importFiles"
      :root-dir-name="importRoot"
      :existing-names="existingNames"
      draft-mode
      @select="handleImportSelected"
    />
    <ImportAgentDialog
      v-if="visible && importVisible && type === 'mdconfig'"
      v-model:visible="importVisible"
      :files="importFiles"
      :root-dir-name="importRoot"
      :existing-names="existingNames"
      draft-mode
      @select="handleImportSelected"
    />
  </el-dialog>
</template>

<style scoped>
/* ponytail: Preset 资源弹窗共用现有暗色变量，append-to-body 子弹窗也显式带类名。 */
:global(.dark .preset-resource-dialog) {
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
:global(.dark .preset-resource-dialog .el-checkbox) {
  --el-checkbox-input-border-color-hover: #93c5fd;
  --el-checkbox-disabled-input-fill: #374151;
  --el-checkbox-disabled-border-color: #9ca3af;
  --el-checkbox-disabled-checked-input-fill: #1e40af;
  --el-checkbox-disabled-checked-input-border-color: #60a5fa;
  --el-checkbox-disabled-checked-icon-color: #ffffff;
}
</style>
