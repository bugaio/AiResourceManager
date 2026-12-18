import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { ResourceType } from '@/types/resource'

export type { ResourceType }

/** 视图模式 */
export type ViewMode = 'grid' | 'list'

/** 主题类型 */
export type Theme = 'light' | 'dark'

/** 获取初始主题：优先localStorage，其次系统偏好 */
function getInitialTheme(): Theme {
  const stored = localStorage.getItem('theme')
  if (stored === 'light' || stored === 'dark') return stored
  if (window.matchMedia('(prefers-color-scheme: dark)').matches) return 'dark'
  return 'light'
}

/** 获取持久化的侧边栏宽度 */
function getStoredSidebarWidth(): number {
  const stored = localStorage.getItem('sidebarWidth')
  if (stored) {
    const num = Number(stored)
    if (num >= 180 && num <= 400) return num
  }
  return 240
}

function getStoredFolderExpansions(): Record<string, string[]> {
  try {
    const value = JSON.parse(localStorage.getItem('expandedFolderIDs') || '{}')
    if (!value || typeof value !== 'object' || Array.isArray(value)) return {}
    return Object.fromEntries(Object.entries(value).filter(([type, ids]) =>
      ['skill', 'mdconfig', 'config', 'prompt', 'preset'].includes(type) &&
      Array.isArray(ids) && ids.every((id) => typeof id === 'string')
    )) as Record<string, string[]>
  } catch { return {} }
}

/** UI状态管理 */
export const useUiStore = defineStore('ui', () => {
  // 当前资源类型
  const currentType = ref<ResourceType>('skill')
  // 视图模式
  const viewMode = ref<ViewMode>('grid')
  // 主题
  const theme = ref<Theme>(getInitialTheme())
  // 侧边栏宽度
  const sidebarWidth = ref<number>(getStoredSidebarWidth())
  // 缺省空集合：新文件夹一律折叠，仅点击时修改持久化状态。
  const expandedFolderIDs = ref(getStoredFolderExpansions())
  // 当前资源类型选中的文件夹；空字符串表示根目录/全部。
  const selectedFolderIDs = ref<Record<string, string>>({})
  function isFolderExpanded(type: string, id: string): boolean {
    return expandedFolderIDs.value[type]?.includes(id) ?? false
  }
  function toggleFolder(type: string, id: string) {
    const ids = expandedFolderIDs.value[type] || []
    expandedFolderIDs.value[type] = ids.includes(id) ? ids.filter((item) => item !== id) : [...ids, id]
    try { localStorage.setItem('expandedFolderIDs', JSON.stringify(expandedFolderIDs.value)) } catch { /* 无法持久化时保留本次会话状态 */ }
  }
  function selectedFolder(type: string): string { return selectedFolderIDs.value[type] || '' }
  function setSelectedFolder(type: string, id: string) { selectedFolderIDs.value[type] = id }

  /** 设置资源类型 */
  function setType(type: ResourceType) {
    currentType.value = type
  }

  /** 设置视图模式 */
  function setViewMode(mode: ViewMode) {
    viewMode.value = mode
  }

  /** 切换主题 */
  function toggleTheme() {
    theme.value = theme.value === 'light' ? 'dark' : 'light'
    applyTheme()
  }

  /** 设置侧边栏宽度 */
  function setSidebarWidth(width: number) {
    sidebarWidth.value = Math.max(180, Math.min(400, width))
    localStorage.setItem('sidebarWidth', String(sidebarWidth.value))
  }

  /** 应用主题到DOM */
  function applyTheme() {
    if (theme.value === 'dark') {
      document.documentElement.classList.add('dark')
    } else {
      document.documentElement.classList.remove('dark')
    }
    localStorage.setItem('theme', theme.value)
  }

  // 初始化时立即应用主题
  applyTheme()

  return {
    currentType,
    viewMode,
    theme,
    sidebarWidth,
    isFolderExpanded,
    toggleFolder,
    selectedFolder,
    setSelectedFolder,
    setType,
    setViewMode,
    toggleTheme,
    setSidebarWidth,
  }
})
