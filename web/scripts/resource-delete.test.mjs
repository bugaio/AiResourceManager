import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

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
const panelSource = handlers('../src/components/resource/ResourcePanel.vue', [
  'handleDelete', 'handleBatchDelete', 'requestDelete', 'doDelete',
  'confirmDelete', 'toggleDeleteAll', 'closeDeleteDialog', 'handleRemoveFromGroup',
])
const ref = (value) => ({ value })
function panel(type = 'skill', options = {}) {
  const resources = Array.from({ length: options.count || 3 }, (_, index) => ({
    id: String.fromCharCode(97 + index), name: `${type}-${index + 1}`, type,
  }))
  const selected = new Set(resources.map((resource) => resource.id))
  const requests = [], errors = [], messages = [], removed = [], deleted = []
  const context = {
    props: { type }, deleting: ref(false), deleteStage: ref('initial'),
    deleteDialogVisible: ref(false), deleteCandidates: ref([]), deleteCheckedIds: ref([]), deleteErrors: ref({}),
    state: ref({ resources: [resources[2]], currentGroupId: 'group', page: 1, total: resources.length }),
    selectionStore: {
      selectedIdsForType(requested) { assert.equal(requested, type); return selected },
      toggleForType(requested, id) { assert.equal(requested, type); selected.delete(id) },
    },
    getResource: options.load || (async (id) => resources.find((resource) => resource.id === id)),
    deleteResource: async (id, opts) => {
      requests.push({ id, opts: { ...opts } })
      if (options.deployed?.includes(id) && !opts.confirm) throw { code: 1004, message: '资源存在关联部署，需确认删除' }
      await options.remove?.(id, opts)
      deleted.push(id)
    },
    resourceStore: { fetchResources: async () => {}, pageSize: 20 },
    deployStore: { fetchTargets: async () => {} },
    groupStore: { fetchGroups: async () => {}, removeResource: async (...args) => removed.push(args) },
    presetStore: { fetchPresets: async () => {} },
    ElMessage: {
      error: (message) => errors.push(message), success: (message) => messages.push(message),
      warning: (message) => messages.push(message),
    },
  }
  runInNewContext(panelSource, context)
  return { context, resources, selected, requests, errors, messages, removed, deleted }
}

for (const type of ['skill', 'mdconfig', 'config', 'prompt']) {
  test(`${type}: first confirmation is a plain complete list; undeployed items delete without a second step`, async () => {
    const p = panel(type)
    await p.context.handleBatchDelete()
    assert.equal(p.context.deleteStage.value, 'initial')
    assert.deepEqual(Array.from(p.context.deleteCandidates.value, (r) => r.id), ['a', 'b', 'c'])
    assert.equal(p.context.deleteCheckedIds.value.length, 0)
    assert.equal(p.requests.length, 0)
    await p.context.confirmDelete()
    assert.deepEqual(p.deleted, ['a', 'b', 'c'])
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

test('template renders a plain list first and checkboxes only for deployed resources', () => {
  const source = readFileSync(new URL('../src/components/resource/ResourcePanel.vue', import.meta.url), 'utf8')
  assert.match(source, /<ul v-if="deleteStage === 'initial'"/)
  assert.match(source, /<el-checkbox-group v-else/)
  assert.match(source, /<div v-if="deleteStage === 'deployed'"/)
  assert.match(source, /max-h-\[45vh\] overflow-y-auto/)
  assert.match(source, /:disabled="deleteStage === 'deployed' && deleteCheckedIds.length === 0"/)
  assert.doesNotMatch(source, /ElMessageBox|UnlinkAndDeleteDialog/)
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
