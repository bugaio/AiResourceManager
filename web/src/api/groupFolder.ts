import request from './request'
import type { ResourceType } from '@/types/resource'

export type FolderType = ResourceType | 'preset'
export interface GroupFolder { id: string; name: string; type: FolderType; sort_order: number }
export interface FolderOrderItem { kind: 'item' | 'folder'; id: string }
export function saveFolderOrder(type: FolderType, folder_id: string, items: FolderOrderItem[]): Promise<void> {
  return request.put(`/group-folders/order/${type}`, { folder_id, items })
}

export function listFolders(type: FolderType): Promise<GroupFolder[]> {
  return request.get('/group-folders', { params: { type } })
}
export function createFolder(name: string, type: FolderType): Promise<GroupFolder> {
  return request.post('/group-folders', { name, type })
}
export function renameFolder(id: string, name: string): Promise<GroupFolder> {
  return request.put(`/group-folders/${id}`, { name })
}
export interface FolderDeletePreview { folder: GroupFolder; groups: { id: string; name: string }[] }
export function folderDeletePreview(id: string): Promise<FolderDeletePreview> {
  return request.get(`/group-folders/${id}/delete-preview`)
}
export function deleteFolder(id: string, group_ids: string[]): Promise<void> {
  return request.delete(`/group-folders/${id}`, { data: { group_ids } })
}
export function releaseFolder(id: string, folder_id: string): Promise<void> {
  return request.post(`/group-folders/${id}/release`, { folder_id })
}
export function moveToFolder(type: FolderType, id: string, folder_id: string): Promise<void> {
  return request.put(`/group-folders/move/${type}/${id}`, { folder_id })
}
