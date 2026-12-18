import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { fetchResources as apiFetchResources } from '@/api/resource'
import { useUiStore } from './ui'
import { useSelectionStore } from './selection'
import type { Resource, ResourceType } from '@/types/resource'

/** 单个资源类型(skill/mdconfig/config/prompt)各自独立的列表状态 */
interface TypeState {
  resources: Resource[]
  loading: boolean
  page: number
  total: number
  search: string
  /** 当前分组('0'=全部) */
  currentGroupId: string
  /** 仅在「全部」分组下生效：true 时只显示未被任何分组包含的资源 */
  ungroupedOnly: boolean
  /** 仅在「全部」分组下生效：按选中的分组 ID 过滤（空=不过滤，显示全部） */
  filterGroupIds: string[]
  /** 当前文件夹包含的分组 ID；文件夹视图下限制筛选范围 */
  folderGroupIds: string[]
  /** 是否处于文件夹范围；空文件夹也必须保持范围过滤 */
  folderScopeActive: boolean
}

const ALL_TYPES: ResourceType[] = ['skill', 'mdconfig', 'config', 'prompt']

/** 后端哨兵值：group_id 传此值表示「仅查未分组资源」 */
const GROUP_UNGROUPED = '__ungrouped__'

function emptyState(): TypeState {
  return {
    resources: [],
    loading: false,
    page: 1,
    total: 0,
    search: '',
    currentGroupId: '0',
    ungroupedOnly: false,
    filterGroupIds: [],
    folderGroupIds: [],
    folderScopeActive: false,
  }
}

/** 资源列表状态管理 — 按 ResourceType 完全隔离
 *
 * 每个 type 拥有独立的 resources/page/search/currentGroupId,
 * 切换 type 不再相互重置。配合「每 type 一个 keep-alive 面板组件」,
 * 各模块的搜索框/分组/分页互不干扰,切换零筛选闪动。
 */
export const useResourceStore = defineStore('resource', () => {
  const ui = useUiStore()

  // 全局共享(所有 type 同一分页大小)
  const pageSize = ref(20)

  // 按 type 分桶的状态
  const states = ref<Record<ResourceType, TypeState>>({
    skill: emptyState(),
    mdconfig: emptyState(),
    config: emptyState(),
    prompt: emptyState(),
  })

  /** 取某 type 的状态(默认当前 type) */
  function st(type?: ResourceType): TypeState {
    return states.value[type ?? ui.currentType]
  }

  // ---- 当前 type 的便捷 getter(给 GroupList / ResourceGrid / ResourceList / ResourceCard 用,零改动) ----
  const resources = computed(() => st().resources)
  const loading = computed(() => st().loading)
  const page = computed(() => st().page)
  const total = computed(() => st().total)
  const search = computed(() => st().search)
  const currentGroupId = computed(() => st().currentGroupId)

  // 各 type 独立的搜索防抖定时器
  const searchTimers: Partial<Record<ResourceType, ReturnType<typeof setTimeout>>> = {}

  /** 获取指定 type 的资源列表(默认当前 type) */
  async function fetchResources(type?: ResourceType) {
    const t = type ?? ui.currentType
    const s = states.value[t]
    s.loading = true
    try {
      // 「全部」分组下：勾选未分组 → 哨兵值；选了筛选分组 → 逗号分隔多分组；否则不过滤。
      // 非「全部」分组：按 currentGroupId 过滤
      let groupParam: string | undefined
      if (s.currentGroupId === '0') {
        if (s.ungroupedOnly) {
          groupParam = GROUP_UNGROUPED
        } else if (s.filterGroupIds.length > 0) {
          groupParam = s.filterGroupIds.join(',')
        } else if (s.folderScopeActive) {
          // 后端空 group_id 表示不筛选；空文件夹必须使用不会命中的哨兵值。
          groupParam = s.folderGroupIds.length > 0 ? s.folderGroupIds.join(',') : '__folder_empty__'
        } else {
          groupParam = undefined
        }
      } else {
        groupParam = s.currentGroupId
      }
      const res = await apiFetchResources({
        type: t,
        page: s.page,
        page_size: pageSize.value,
        search: s.search || undefined,
        group_id: groupParam,
      })
      s.resources = res.list
      s.total = res.total
    } catch (_e) {
      s.resources = []
      s.total = 0
    } finally {
      s.loading = false
    }
  }

  /** 设置页码并刷新 */
  function setPage(p: number, type?: ResourceType) {
    const t = type ?? ui.currentType
    states.value[t].page = p
    fetchResources(t)
  }

  /** 设置搜索关键词(防抖300ms),按 type 独立 */
  function setSearch(keyword: string, type?: ResourceType) {
    const t = type ?? ui.currentType
    states.value[t].search = keyword
    if (searchTimers[t]) clearTimeout(searchTimers[t])
    searchTimers[t] = setTimeout(() => {
      states.value[t].page = 1
      fetchResources(t)
    }, 300)
  }

  /** 设置当前分组并刷新 */
  function setGroupId(id: string, type?: ResourceType) {
    const t = type ?? ui.currentType
    const s = states.value[t]
    s.currentGroupId = id
    // 离开「全部」分组时，未分组筛选与分组筛选失去意义，复位
    if (id !== '0') {
      s.ungroupedOnly = false
      s.filterGroupIds = []
    }
    s.page = 1
    fetchResources(t)
    // 切换分组时清空该 type 的选中(同 type 内,符合预期)
    useSelectionStore().clearForType(t)
  }

  /** 切换「仅看未分组」筛选(仅在「全部」分组下有意义) */
  function setUngroupedOnly(val: boolean, type?: ResourceType) {
    const t = type ?? ui.currentType
    const s = states.value[t]
    s.ungroupedOnly = val
    // 与分组筛选互斥
    if (val) s.filterGroupIds = []
    s.page = 1
    fetchResources(t)
    useSelectionStore().clearForType(t)
  }

  /** 设置当前文件夹范围；文件夹视图等同于该范围内的「全部」。 */
  function setFolderGroupIds(ids: string[], type?: ResourceType, active = ids.length > 0) {
    const t = type ?? ui.currentType
    const s = states.value[t]
    s.folderGroupIds = ids
    s.folderScopeActive = active
    s.currentGroupId = '0'
    s.filterGroupIds = []
    s.ungroupedOnly = false
    s.page = 1
    fetchResources(t)
    useSelectionStore().clearForType(t)
  }

  /** 设置「全部」下的分组筛选(多选;传空数组=不过滤) */
  function setFilterGroupIds(ids: string[], type?: ResourceType) {
    const t = type ?? ui.currentType
    const s = states.value[t]
    s.filterGroupIds = ids
    // 与未分组筛选互斥
    if (ids.length > 0) s.ungroupedOnly = false
    s.page = 1
    fetchResources(t)
    useSelectionStore().clearForType(t)
  }

  /** 本地移除某资源(WS 删除事件用,不知 type 时遍历所有桶) */
  function removeResourceLocally(id?: string, uuid?: string): string | null {
    for (const t of ALL_TYPES) {
      const arr = states.value[t].resources
      const idx = arr.findIndex(
        (r) => (id && r.id === id) || (uuid && (r as any).uuid === uuid),
      )
      if (idx !== -1) {
        const name = arr[idx].name
        arr.splice(idx, 1)
        states.value[t].total = Math.max(0, states.value[t].total - 1)
        return name
      }
    }
    return null
  }

  return {
    states,
    pageSize,
    resources,
    loading,
    page,
    total,
    search,
    currentGroupId,
    fetchResources,
    setPage,
    setSearch,
    setGroupId,
    setUngroupedOnly,
    setFilterGroupIds,
    setFolderGroupIds,
    removeResourceLocally,
  }
})
