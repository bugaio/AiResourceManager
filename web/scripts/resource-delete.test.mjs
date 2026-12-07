import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'
import * as Vue from 'vue'
import { compile } from '@vue/compiler-dom'
import { parse } from '@vue/compiler-sfc'
import { renderToString } from '@vue/server-renderer'

// Run actual SFC handlers with only their API/store boundaries replaced.
function handlers(file, names) {
  const source = readFileSync(new URL(file, import.meta.url), 'utf8')
    .match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  const ast = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true)
  return names.map((name) => {
    const fn = ast.statements.find((node) => ts.isFunctionDeclaration(node) && node.name?.text === name)
    assert.ok(fn, `${file}: ${name}`)
    return ts.transpileModule(fn.getText(ast), { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText
  }).join('\n')
}
const panelSource = handlers('../src/components/resource/ResourceDeleteDialog.vue', [
  'toggleResourceDetails', 'handleTypeChange', 'toggleDeleteOne', 'resetDelete', 'requestDelete', 'doDelete', 'confirmDelete', 'toggleDeleteAll', 'closeDeleteDialog', 'refreshDeleted', 'finishGroup', 'loadGroupMembers', 'reloadGroup', 'openGroup', 'associationSnapshot', 'assertLinksLoaded',
]) + handlers('../src/components/resource/ResourcePanel.vue', ['handleDelete', 'handleBatchDelete', 'handleRemoveFromGroup'])
const ref = (value) => ({ value })
function panel(type = 'skill', options = {}) {
  const resources = Array.from({ length: options.count || 3 }, (_, index) => ({
    id: String.fromCharCode(97 + index), name: `${type}-${index + 1}`, type, group_links: [], preset_links: [],
  }))
  const selected = new Set(resources.map((resource) => resource.id))
  const requests = [], errors = [], messages = [], removed = [], deleted = [], cacheRemovals = []
  const context = {
    props: { type }, contextGroupId: ref('0'), mutationStarted: ref(false), sessionType: ref(type), requestSequence: 0, loading: ref(false), loadError: ref(''), progress: ref(''), deleteTarget: ref(null), deletedIds: ref(new Set()), requiredIds: ref(null), deployedIds: ref(new Set()), groupOnlyRetry: ref(false), deleting: ref(false), deleteStage: ref('initial'),
    deleteDialogVisible: ref(false), deleteCandidates: ref([]), deleteCheckedIds: ref([]), collapsedResourceIds: ref(new Set()), deleteErrors: ref({}),
    state: ref({ resources: [resources[2]], currentGroupId: 'group', page: 1, total: resources.length }),
    selectionStore: {
      selectedIdsForType(requested) { assert.equal(requested, type); return selected },
      toggleForType(requested, id) { assert.equal(requested, type); selected.delete(id) },
    },
    getResource: options.load ? async (id) => ({ group_links: [], preset_links: [], ...await options.load(id) }) : async (id) => resources.find((resource) => resource.id === id),
    deleteResource: async (id, opts) => {
      requests.push({ id, opts: { ...opts } })
      if (options.deployed?.includes(id) && !opts.confirm) throw { code: 1004, message: '资源存在关联部署，需确认删除' }
      await options.remove?.(id, opts)
      deleted.push(id)
    },
    resourceStore: { fetchResources: async () => {}, pageSize: 20 },
    deployStore: { fetchTargets: async () => {} },
    groupStore: { fetchGroups: async () => {}, removeResource: async (...args) => removed.push(args) },
    presetStore: {
      fetchPresets: async () => {}, removeDeletedResources: (ids) => cacheRemovals.push([...ids]),
      loadCurrentResources: async () => { context.presetReloads++ },
    },
    presetReloads: 0,
    ElMessage: {
      error: (message) => errors.push(message), success: (message) => messages.push(message),
      warning: (message) => messages.push(message),
    },
  }
  Object.defineProperty(context, 'selectableCandidates', { get: () => ({ value: context.deleteCandidates.value.filter((resource) => !context.deleteTarget.value || !resource.owner_preset_id) }) })
  Object.defineProperty(context, 'selectable', { get: () => ({ value: !!context.deleteTarget.value || context.deleteStage.value === 'deployed' }) })
  Object.defineProperty(context, 'remainingCount', { get: () => ({ value: context.requiredIds.value?.filter((id) => !context.deletedIds.value.has(id)).length || 0 }) })
  runInNewContext(panelSource, context)
  context.deleteDialog = ref({ requestDelete: context.requestDelete })
  return { context, resources, selected, requests, errors, messages, removed, deleted, cacheRemovals }
}

for (const type of ['skill', 'mdconfig', 'config', 'prompt']) {
  test(`${type}: cross-page details retain every Preset link for single and batch deletion`, async () => {
    const links = [{ id: 'p1', name: 'first' }, { id: 'p2', name: 'second' }]
    const p = panel(type, { load: async (id) => ({ id, name: id, type, preset_links: links }) })
    await p.context.handleBatchDelete()
    assert.equal(p.context.deleteCandidates.value.length, 3)
    for (const candidate of p.context.deleteCandidates.value) assert.deepEqual(candidate.preset_links, links)
    p.context.closeDeleteDialog()
    await p.context.handleDelete(p.resources[0])
    assert.deepEqual(p.context.deleteCandidates.value[0].preset_links, links)
    p.context.closeDeleteDialog()
    assert.deepEqual(p.cacheRemovals, [])
  })
  test(`${type}: first confirmation is a plain complete list; undeployed items delete without a second step`, async () => {
    const p = panel(type)
    await p.context.handleBatchDelete()
    assert.equal(p.context.deleteStage.value, 'initial')
    assert.deepEqual(Array.from(p.context.deleteCandidates.value, (r) => r.id), ['a', 'b', 'c'])
    assert.equal(p.context.deleteCheckedIds.value.length, 0)
    assert.equal(p.requests.length, 0)
    await p.context.confirmDelete()
    assert.deepEqual(p.deleted, ['a', 'b', 'c'])
    assert.equal(p.context.presetReloads, 1)
    assert.ok(p.requests.every(({ opts }) => opts.confirm === false && opts.unlink === true))
    assert.equal(p.context.deleteDialogVisible.value, false)
  })

  test(`${type}: ten deployed items await one second confirmation, default all checked`, async () => {
    const ids = Array.from({ length: 10 }, (_, i) => String.fromCharCode(97 + i))
    const p = panel(type, { count: 10, deployed: ids })
    await p.context.handleBatchDelete()
    await p.context.confirmDelete()
    assert.equal(p.context.deleteStage.value, 'deployed')
    assert.deepEqual(Array.from(p.context.deleteCheckedIds.value), ids)
    assert.equal(p.deleted.length, 0, 'first confirmation must never delete a deployed resource')
    assert.equal(p.selected.size, 10)
    await p.context.confirmDelete()
    assert.deepEqual(p.deleted, ids)
    assert.equal(p.requests.length, 20, 'one check and one confirmed deletion per deployed resource')
    assert.ok(p.requests.slice(10).every(({ opts }) => opts.confirm === true))
    assert.equal(p.context.deleteDialogVisible.value, false)
  })

  test(`${type}: mixed batch deletes undeployed items first; second step only contains deployed items`, async () => {
    const p = panel(type, { deployed: ['b', 'c'] })
    await p.context.handleBatchDelete()
    await p.context.confirmDelete()
    assert.deepEqual(p.deleted, ['a'])
    assert.deepEqual(Array.from(p.context.deleteCandidates.value, (r) => r.id), ['b', 'c'])
    p.context.deleteCheckedIds.value = ['b']
    await p.context.confirmDelete()
    assert.deepEqual(p.deleted, ['a', 'b'])
    assert.deepEqual([...p.selected], ['c'])
    assert.equal(p.context.deleteDialogVisible.value, false)
  })
}

test('cancel first step performs no deletion; cancel second step preserves all deployed resources', async () => {
  const p = panel('skill', { deployed: ['b', 'c'] })
  await p.context.handleBatchDelete()
  p.context.closeDeleteDialog()
  await p.context.confirmDelete()
  assert.equal(p.requests.length, 0)
  await p.context.handleBatchDelete()
  await p.context.confirmDelete()
  p.context.closeDeleteDialog()
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a'])
  assert.deepEqual([...p.selected], ['b', 'c'])
})

test('second-step all selection can be cleared; zero checked prevents confirmed deletion', async () => {
  const p = panel('skill', { deployed: ['a', 'b', 'c'] })
  await p.context.handleBatchDelete()
  await p.context.confirmDelete()
  p.context.toggleDeleteAll(false)
  await p.context.confirmDelete()
  assert.equal(p.requests.length, 3)
  p.context.toggleDeleteAll(true)
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a', 'b', 'c'])
})

test('single deployed resource also requires the separate second confirmation', async () => {
  const p = panel('prompt', { deployed: ['a'] })
  await p.context.handleDelete(p.resources[0])
  await p.context.confirmDelete()
  assert.equal(p.deleted.length, 0)
  assert.equal(p.context.deleteCheckedIds.value[0], 'a')
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a'])
})

test('one failed detail prevents opening an incomplete list', async () => {
  const p = panel('skill', { load: async () => { throw new Error('detail unavailable') } })
  await p.context.handleBatchDelete()
  assert.equal(p.context.deleteDialogVisible.value, false)
  assert.equal(p.requests.length, 0)
  assert.deepEqual(p.errors, ['detail unavailable'])
})

for (const deployed of [[], ['a', 'b', 'c']]) {
  test(`failure retains retry state without re-deleting successes (deployed=${deployed.length > 0})`, async () => {
    let fail = true
    const p = panel('config', { deployed, remove: async (id) => { if (id === 'b' && fail) throw new Error('write failed') } })
    await p.context.handleBatchDelete()
    await p.context.confirmDelete()
    if (deployed.length) await p.context.confirmDelete()
    assert.deepEqual(p.deleted, ['a', 'c'])
    assert.deepEqual(p.cacheRemovals, [['a', 'c']], 'only successful IDs leave the Preset cache')
    assert.deepEqual([...p.selected], ['b'])
    assert.equal(p.context.deleteErrors.value.b, 'write failed')
    assert.equal(p.context.deleteDialogVisible.value, true)
    fail = false
    await p.context.confirmDelete()
    assert.deepEqual(p.deleted, ['a', 'c', 'b'])
    assert.equal(p.context.deleteDialogVisible.value, false)
  })
}

test('ordinary failure and deployed resources in one batch are not confused', async () => {
  const p = panel('config', { deployed: ['c'], remove: async (id) => { if (id === 'b') throw new Error('blocked') } })
  await p.context.handleBatchDelete()
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a'])
  assert.deepEqual(Array.from(p.context.deleteCandidates.value, (r) => r.id), ['c'])
  assert.match(p.errors[0], /config-2.*blocked/)
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a', 'c'])
  assert.deepEqual([...p.selected], ['b'])
})

test('refresh failure cannot skip the second deployment confirmation', async () => {
  const p = panel('skill', { deployed: ['b', 'c'] })
  p.context.presetStore.fetchPresets = async () => { throw new Error('refresh unavailable') }
  await p.context.handleBatchDelete()
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a'])
  assert.equal(p.context.deleteStage.value, 'deployed')
  assert.match(p.errors[0], /刷新列表失败/)
})

test('duplicate submission and close during processing do not duplicate deletion', async () => {
  let proceed
  const gate = new Promise((resolve) => { proceed = resolve })
  const p = panel('skill', { remove: () => gate })
  await p.context.handleDelete(p.resources[0])
  const pending = p.context.confirmDelete()
  await p.context.confirmDelete()
  p.context.closeDeleteDialog()
  assert.equal(p.context.deleteDialogVisible.value, true)
  proceed()
  await pending
  assert.equal(p.requests.length, 1)
})

test('shared dialog keeps header/footer visible and association names complete', () => {
  const source = readFileSync(new URL('../src/components/resource/ResourceDeleteDialog.vue', import.meta.url), 'utf8')
  const css = readFileSync(new URL('../src/styles/tailwind.css', import.meta.url), 'utf8')
  assert.match(source, /v-if="selectable"/)
  assert.match(source, /aria-label="其他分组"/)
  assert.match(source, /aria-label="关联 Preset"/)
  assert.match(source, /Array.isArray\(resource.group_links\) && Array.isArray\(resource.preset_links\)/)
  assert.match(source, /append-to-body/)
  assert.match(css, /max-height: 90dvh/)
  assert.match(css, /min-height: 0; overflow: hidden/)
  assert.match(css, /overscroll-behavior: contain/)
})

test('remove-from-group does not delete the resource', async () => {
  const p = panel()
  await p.context.handleRemoveFromGroup(p.resources[0])
  assert.deepEqual(p.removed, [['group', 'a']])
  assert.equal(p.requests.length, 0)
})
for (const file of ['ResourceCard.vue', 'ResourceList.vue']) {
  test(`${file}: delete and remove-from-group emit different events`, () => {
    const source = handlers(`../src/components/resource/${file}`, ['handleCommand'])
    const resource = { id: 'a' }, emitted = []
    for (const isAllGroup of [true, false]) {
      const command = runInNewContext(`${source}\nhandleCommand`, {
        props: { resource }, isAllGroup: ref(isAllGroup), emit: (...args) => emitted.push(args),
      })
      command('delete', resource)
      command('removeFromGroup', resource)
    }
    assert.deepEqual(emitted.map(([event]) => event), ['delete', 'removeFromGroup', 'delete', 'removeFromGroup'])
  })
}

function groupPanel(options = {}) {
  const p = panel('skill', options)
  const calls = [], groups = []
  let members = options.members || p.resources
  p.context.fetchResources = async (params) => {
    calls.push(params)
    if (options.listError) throw new Error('association query unavailable')
    await options.beforeList?.(params)
    return { list: members.slice((params.page - 1) * 100, params.page * 100).map((resource) => ({ group_links: [], preset_links: [], ...resource })), total: members.length }
  }
  p.context.groupStore.deleteGroup = async (id) => { await options.deleteGroup?.(); groups.push(id) }
  p.context.resourceStore.setGroupId = () => {}
  p.context.deleteResource = async (id, opts) => {
    p.requests.push({ id, opts })
    if (options.deployed?.includes(id) && !opts.confirm) throw { code: 1004 }
    await options.remove?.(id, opts)
    p.deleted.push(id)
    members = members.filter((resource) => resource.id !== id)
  }
  return { ...p, calls, groups, setMembers: (value) => { members = value } }
}

test('group: default unchecked deletes only group after fresh validation', async () => {
  const p = groupPanel()
  await p.context.openGroup({ id: 'g', name: 'group' })
  assert.equal(p.context.deleteCheckedIds.value.length, 0)
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, [])
  assert.deepEqual(p.groups, ['g'])
  assert.equal(p.calls.length, 2)
})

test('group: individual, select-all and clear selection', async () => {
  const p = groupPanel()
  await p.context.openGroup({ id: 'g' })
  p.context.toggleDeleteOne('a', true)
  assert.deepEqual(Array.from(p.context.deleteCheckedIds.value), ['a'])
  p.context.toggleDeleteAll(true)
  assert.equal(p.context.deleteCheckedIds.value.length, 3)
  p.context.toggleDeleteAll(false)
  assert.equal(p.context.deleteCheckedIds.value.length, 0)
})

test('group: 205 resources load sequential pages with complete associations, no details', async () => {
  const members = Array.from({ length: 205 }, (_, i) => ({ id: String(i), name: String(i), group_links: [{ id: 'other', name: 'other' }], preset_links: [{ id: 'p', name: 'preset' }] }))
  const p = groupPanel({ members, load: async () => { throw new Error('N+1 forbidden') } })
  await p.context.openGroup({ id: 'g' })
  assert.equal(p.context.deleteCandidates.value.length, 205)
  assert.deepEqual(p.calls.map((call) => call.page), [1, 2, 3])
  assert.ok(p.calls.every((call) => call.page_size === 100))
  assert.equal(p.context.deleteCandidates.value[204].preset_links[0].name, 'preset')
})

test('group: association failure blocks all deletion', async () => {
  const p = groupPanel({ listError: true })
  await p.context.openGroup({ id: 'g' })
  await p.context.confirmDelete()
  assert.match(p.context.loadError.value, /association query/)
  assert.deepEqual(p.groups, [])
  assert.deepEqual(p.deleted, [])
})

test('group: changed links or membership require renewed confirmation', async () => {
  const p = groupPanel()
  await p.context.openGroup({ id: 'g' })
  p.context.toggleDeleteOne('a', true)
  p.setMembers(p.resources.map((resource) => ({ ...resource, preset_links: [{ id: 'new', name: 'new preset' }] })))
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, [])
  assert.equal(p.context.deleteCandidates.value[0].preset_links[0].id, 'new')
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a'])
  assert.deepEqual(p.groups, ['g'])
})

test('group: deployment cancel and unchecked pending member always preserve group', async () => {
  const p = groupPanel({ deployed: ['b', 'c'] })
  await p.context.openGroup({ id: 'g' })
  p.context.toggleDeleteAll(true)
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a'])
  p.context.toggleDeleteOne('c', false)
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a', 'b'])
  assert.deepEqual(p.groups, [])
  assert.equal(p.context.remainingCount.value, 1)
  p.context.closeDeleteDialog()
  assert.deepEqual(p.groups, [])
})

test('group: partial failure updates caches and retries only remaining resources', async () => {
  let fail = true
  const p = groupPanel({ remove: async (id) => { if (id === 'b' && fail) throw new Error('blocked') } })
  await p.context.openGroup({ id: 'g' })
  p.context.toggleDeleteAll(true)
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a', 'c'])
  assert.deepEqual(p.cacheRemovals, [['a', 'c']])
  assert.deepEqual(p.groups, [])
  fail = false
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a', 'c', 'b'])
  assert.deepEqual(p.groups, ['g'])
})

test('group: group deletion failure retries group alone', async () => {
  let fail = true
  const p = groupPanel({ deleteGroup: async () => { if (fail) throw new Error('group blocked') } })
  await p.context.openGroup({ id: 'g' })
  p.context.toggleDeleteAll(true)
  await p.context.confirmDelete()
  assert.equal(p.context.groupOnlyRetry.value, true)
  fail = false
  await p.context.confirmDelete()
  assert.deepEqual(p.deleted, ['a', 'b', 'c'])
  assert.equal(p.requests.length, 3)
  assert.deepEqual(p.groups, ['g'])
})

test('group: old load cannot replace a new open or a closed dialog', async () => {
  let release
  let first = true
  const gate = new Promise((resolve) => { release = resolve })
  const p = groupPanel({ beforeList: async () => { if (first) { first = false; await gate } } })
  const old = p.context.openGroup({ id: 'old' })
  await p.context.openGroup({ id: 'new' })
  p.context.closeDeleteDialog()
  release()
  await old
  assert.equal(p.context.deleteTarget.value.id, 'new')
  assert.equal(p.context.deleteDialogVisible.value, false)
  assert.equal(p.context.loading.value, false)
})

 test('group: switching type during final read preflight invalidates every pending write', async () => {
  let release
  let requests = 0
  const gate = new Promise((resolve) => { release = resolve })
  const p = groupPanel({ beforeList: async () => { if (++requests === 2) await gate } })
  await p.context.openGroup({ id: 'g' })
  p.context.toggleDeleteAll(true)
  const pending = p.context.confirmDelete()
  p.context.props.type = 'prompt'
  p.context.handleTypeChange()
  release()
  await pending
  assert.deepEqual(p.deleted, [])
  assert.deepEqual(p.groups, [])
  assert.equal(p.context.deleteDialogVisible.value, false)
 })

 test('group: switching type after first write retains original type and locked operation', async () => {
  let release, started
  const gate = new Promise((resolve) => { release = resolve })
  const firstWrite = new Promise((resolve) => { started = resolve })
  const p = groupPanel({ remove: () => { started(); return gate } })
  await p.context.openGroup({ id: 'g' })
  p.context.toggleDeleteAll(true)
  const pending = p.context.confirmDelete()
  await firstWrite
  assert.equal(p.context.mutationStarted.value, true)
  p.context.props.type = 'prompt'
  p.context.handleTypeChange()
  assert.equal(p.context.deleteDialogVisible.value, true)
  assert.equal(p.context.sessionType.value, 'skill')
  release()
  await pending
  assert.deepEqual(p.deleted, ['a', 'b', 'c'])
  assert.deepEqual(p.groups, ['g'])
 })

test('group: private members remain visible but selection and guarded execution exclude them', async () => {
 const members = [{ id: 'a', name: 'global' }, { id: 'b', name: 'private', owner_preset_id: 'owner' }, { id: 'c', name: 'global-2' }]
 const p = groupPanel({ members })
 await p.context.openGroup({ id: 'g' })
 assert.equal(p.context.deleteCandidates.value.length, 3)
 assert.equal(p.context.deleteCheckedIds.value.length, 0)
 p.context.toggleDeleteOne('b', true)
 assert.equal(p.context.deleteCheckedIds.value.length, 0)
 p.context.toggleDeleteAll(true)
 assert.deepEqual(Array.from(p.context.deleteCheckedIds.value), ['a', 'c'])
 p.context.toggleDeleteOne('c', false)
 assert.equal(p.context.deleteCheckedIds.value.length, 1)
 p.context.deleteCheckedIds.value = ['a', 'b', 'c']
 await p.context.confirmDelete()
 assert.deepEqual(p.deleted, ['a', 'c'])
 assert.ok(p.requests.every(({ id }) => id !== 'b'))
 assert.deepEqual(p.groups, ['g'])
 const source = readFileSync(new URL('../src/components/resource/ResourceDeleteDialog.vue', import.meta.url), 'utf8')
 assert.match(source, /Preset 私有资源不可在此删除/)
 assert.match(source, /!!deleteTarget && !!resource.owner_preset_id/)
 assert.match(source, /selectableCheckedCount.value > 0 && !deleteAllChecked.value/)
})

// Compile and render the actual SFC template; names must reach both confirmation stages.
const deleteTemplate = parse(readFileSync(new URL('../src/components/resource/ResourceDeleteDialog.vue', import.meta.url), 'utf8')).descriptor.template.content
const deleteRender = new Function('Vue', ts.transpileModule(compile(deleteTemplate, { mode: 'function', prefixIdentifiers: true, expressionPlugins: ['typescript'] }).code, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText)(Vue)
async function renderDelete(p) {
  const context = Object.fromEntries(Object.entries(p.context).map(([key, value]) => [key, value && Object.hasOwn(value, 'value') ? value.value : value]))
  context.selectable = p.context.selectable.value
  context.selectableCandidates = p.context.selectableCandidates.value
  context.remainingCount = p.context.remainingCount.value
  context.selectableCheckedCount = context.deleteCheckedIds.length
  context.deleteAllChecked = false
  context.deleteIndeterminate = false
  const passthrough = { inheritAttrs: false, setup(_, { slots }) { return () => [slots.default?.(), slots.title?.(), slots.footer?.()] } }
  return renderToString(Vue.createSSRApp({ render: deleteRender, setup: () => context }).component('el-dialog', passthrough).component('el-alert', passthrough).component('el-checkbox', passthrough).component('el-button', passthrough))
}
test('resource details collapse independently, preserve selection, and reopen expanded', async () => {
  const p = panel('skill')
  await p.context.requestDelete(['a', 'b'])
  assert.equal(p.context.collapsedResourceIds.value.size, 0)
  p.context.deleteCheckedIds.value = ['a']
  p.context.toggleResourceDetails('a')
  assert.equal(p.context.collapsedResourceIds.value.has('a'), true)
  assert.equal(p.context.collapsedResourceIds.value.has('b'), false)
  const html = await renderDelete(p)
  assert.match(html, /aria-expanded="false"/)
  assert.match(html, /id="resource-associations-a"[^>]*style="display:none;/)
  assert.ok(html.includes('skill-1'), 'resource header remains visible')
  assert.deepEqual(p.context.deleteCheckedIds.value, ['a'])
  assert.equal(p.requests.length, 0)
  p.context.toggleResourceDetails('a')
  assert.equal(p.context.collapsedResourceIds.value.has('a'), false)
  p.context.toggleResourceDetails('b')
  p.context.closeDeleteDialog()
  await p.context.requestDelete(['a', 'b'])
  assert.equal(p.context.collapsedResourceIds.value.size, 0)
})
for (const mode of ['single', 'batch', 'group']) {
  test(`${mode}: actual template shows every group and Preset in both deployment stages`, async () => {
    const group_links = [{ id: 'g', name: 'CURRENT_GROUP' }, { id: 'g2', name: 'OTHER_GROUP_TWO' }, { id: 'g3', name: 'OTHER_GROUP_THREE' }]
    const preset_links = [{ id: 'p1', name: 'PRESET_ONE' }, { id: 'p2', name: 'PRESET_TWO' }]
    const p = mode === 'group' ? groupPanel({ deployed: ['a'], members: [{ id: 'a', name: 'resource', group_links, preset_links }] }) : panel('skill', { count: mode === 'single' ? 1 : 3, deployed: ['a'], load: async (id) => ({ id, name: id, group_links, preset_links }) })
    if (mode === 'group') { await p.context.openGroup({ id: 'g', name: 'target' }); p.context.toggleDeleteAll(true) }
    else await p.context.requestDelete(p.resources.map((r) => r.id))
    for (const stage of ['initial', 'deployed']) {
      assert.equal(p.context.deleteStage.value, stage)
      const html = await renderDelete(p)
      for (const name of ['OTHER_GROUP_TWO', 'OTHER_GROUP_THREE', 'PRESET_ONE', 'PRESET_TWO']) assert.ok(html.includes(name), `${mode}/${stage}: ${name}`)
      assert.equal(html.includes('CURRENT_GROUP'), mode !== 'group')
      if (stage === 'initial') await p.context.confirmDelete()
    }
  })
}
for (const type of ['skill', 'mdconfig', 'config', 'prompt']) {
  for (const mode of ['single', 'batch']) {
    test(`${type}/${mode}: current group is excluded in both stages and context resets for all resources`, async () => {
      const group_links = [{ id: 'a-group', name: 'CURRENT_A' }, { id: 'b-group', name: 'OTHER_B' }]
      const p = panel(type, { load: async (id) => ({ id, name: id, group_links, preset_links: [{ id: 'p', name: 'PRESET_LINK' }] }), deployed: ['a', 'b'] })
      const ids = mode === 'single' ? ['a'] : ['a', 'b']
      await p.context.requestDelete(ids, 'a-group')
      assert.equal(p.context.deleteTarget.value, null, 'resource deletion must not become group deletion')
      p.context.state.value.currentGroupId = 'b-group'
      for (const stage of ['initial', 'deployed']) {
        assert.equal(p.context.deleteStage.value, stage)
        const html = await renderDelete(p)
        assert.ok(!html.includes('CURRENT_A'))
        assert.ok(html.includes('OTHER_B'))
        assert.ok(html.includes('PRESET_LINK'))
        if (stage === 'initial') await p.context.confirmDelete()
      }
      p.context.closeDeleteDialog()
      await p.context.requestDelete(ids)
      assert.ok((await renderDelete(p)).includes('CURRENT_A'), 'all-resources entry must show every group')
    })
  }
}
test('resource panel passes the current group to the shared deletion entry', async () => {
  const source = handlers('../src/components/resource/ResourcePanel.vue', ['requestDelete'])
  const calls = []
  const context = { state: ref({ currentGroupId: 'a-group' }), deleteDialog: ref({ requestDelete: async (...args) => calls.push(args) }) }
  runInNewContext(source, context)
  await context.requestDelete(['a', 'b'])
  assert.deepEqual(Array.from(calls[0][0]), ['a', 'b'])
  assert.equal(calls[0][1], 'a-group')
})
for (const mode of ['single', 'group']) {
  test(`${mode}: old backend missing association arrays blocks deletion`, async () => {
    const p = mode === 'group' ? groupPanel({ members: [{ id: 'a', name: 'old', group_links: undefined }] }) : panel('skill', { load: async (id) => ({ id, preset_links: undefined }) })
    if (mode === 'group') await p.context.openGroup({ id: 'g' })
    else await p.context.requestDelete(['a'])
    await p.context.confirmDelete()
    assert.equal(p.requests.length, 0)
    assert.ok((p.context.loadError.value || p.errors.join()).includes('后端未返回完整'))
  })
}
test('ordinary batch: existing detail requests remain bounded and retain every resource', async () => {
  const p = panel('skill', { count: 205 })
  let active = 0, peak = 0, calls = 0
  const get = p.context.getResource
  p.context.getResource = async (id) => { calls++; active++; peak = Math.max(peak, active); try { return await get(id) } finally { active-- } }
  await p.context.requestDelete(p.resources.map((r) => r.id))
  assert.equal(p.context.deleteCandidates.value.length, 205)
  assert.equal(calls, 205)
  assert.equal(peak, 1)
})

for (const mode of ['single', 'batch', 'group']) {
 test(`${mode}: null association arrays block every deletion`, async () => {
  const p = mode === 'group' ? groupPanel({ members: [{ id: 'a', group_links: null, preset_links: [] }] }) : panel('skill', { load: async (id) => ({ id, group_links: [], preset_links: null }) })
  if (mode === 'group') await p.context.openGroup({ id: 'g' })
  else await p.context.requestDelete(mode === 'batch' ? ['a', 'b'] : ['a'])
  await p.context.confirmDelete()
  assert.equal(p.requests.length, 0)
  assert.ok((p.context.loadError.value || p.errors.join()).includes('后端未返回完整'))
 })
}
