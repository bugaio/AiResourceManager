import type { Resource } from './resource'
import type { Deployment } from './deploy'

/** Preset 主体 */
export interface Preset {
  sort_order: number
  id: string
  folder_id?: string
  name: string
  description: string
  created_at: string
  updated_at: string
  /** 关联+私有资源总数 */
  resource_count: number
  /** 私有资源数 */
  private_count: number
  /** 关联资源数 */
  linked_count: number
  /** 该 preset 的所有部署记录 */
  deployments?: Deployment[]
  /** 该 preset 在每个已部署路径组下的漂移汇总，key=路径组 ID */
  group_drifts?: Record<string, PresetGroupDrift>
}

/** preset 在某路径组下的漂移汇总 */
export interface PresetGroupDrift {
  group_id: string
  group_name: string
  /** preset 已有但该路径组尚未部署的资源数（含缺失类型） */
  pending: number
  /** 该路径组残留但已不在 preset 的资源数 */
  stale: number
  /** preset 含该类型资源、但路径组未配置对应子路径的类型（需先补路径再部署） */
  missing_types?: string[]
}

/** Preset 视图下的资源（带归属信息） */
export interface PresetResource extends Resource {
  /** owner_preset_id 非空 → 私有；空 → 关联 */
  owner_preset_id?: string | null
}

/** Preset 关联信息（用于资源被锁后展示） */
export interface PresetLinkInfo {
  id: string
  name: string
}

/** 创建 Preset 请求 */
export interface CreatePresetReq {
  name: string
  description?: string
}

/** 更新 Preset 请求 */
export interface UpdatePresetReq {
  name?: string
  description?: string
}

/** 部署 Preset 请求 */
export interface DeployPresetReq {
  /** 显式选择的资源 ID；全选/旧调用省略以保持动态全量 */
  resource_ids?: string[]
  /** 已有路径组 ID（与 manual_paths 二选一） */
  path_group_id?: string
  /** 手动填写的子路径（与 path_group_id 二选一） */
  manual_paths?: {
    skill_path?: string
    mdconfig_path?: string
    mdconfig_paths?: string[]
    config_path?: string
    config_paths?: string[]
    prompt_path?: string
  }
  /** 是否启用跟踪 */
  track?: boolean
  /** 强制覆盖（重新部署时使用） */
  force?: boolean
  /** config 资源 ID → 目标路径分配（多条 config 路径时由弹窗回传） */
  config_assignments?: Record<string, string>
  /** mdconfig 资源 ID → 目标目录分配（多条 mdconfig 路径时由弹窗回传） */
  mdconfig_assignments?: Record<string, string>
}
