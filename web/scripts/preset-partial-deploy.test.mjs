import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

const dialog = readFileSync(new URL('../src/components/preset/DeployPresetDialog.vue', import.meta.url), 'utf8')
const sidebar = readFileSync(new URL('../src/components/preset/PresetSidebar.vue', import.meta.url), 'utf8')

test('preset deploy defaults to all resources and snapshots partial selection', () => {
  assert.match(dialog, /selectedResourceIDs\.value = props\.resources\.map\(\(r\) => r\.id\)/)
  assert.match(dialog, /resource_ids: allSelected\.value \? undefined : \[\.\.\.selectedResourceIDs\.value\]/)
  assert.match(dialog, /selectedResourceIDs\.length === 0/)
  assert.match(dialog, /:indeterminate="someSelected"/)
  assert.match(dialog, /resources.length === 0/)
  assert.match(dialog, /resourceGroups/)
  assert.match(dialog, /:indeterminate="group.someSelected"/)
  assert.match(dialog, /setTypeResources\(group.type, Boolean\(\$event\)\)/)
  assert.match(dialog, /max-height: calc\(100dvh - 32px\)/)
  assert.match(dialog, /\.el-dialog__body \{[\s\S]*?overflow-y: auto/)
})

test('conflict confirmation deploys the pending request snapshot', () => {
  assert.match(dialog, /pendingDeploySpec\.value = deployReq/)
  assert.match(dialog, /await doDeploy\(pendingDeploySpec\.value\)/)
  assert.match(dialog, /\.\.\.deployReq/)
})

test('group health checks only actual deployment targets and skips empty paths', () => {
  assert.match(sidebar, /items\.flatMap\(\(item\) => item\.matchedDeployments\.map\(\(dep\) => dep\.target_path\)\)/)
  assert.match(sidebar, /if \(targetPaths\.size === 0\)/)
})
