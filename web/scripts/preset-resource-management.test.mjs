import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import ts from 'typescript'

const source = readFileSync(new URL('../src/components/preset/ManagePresetResourcesDialog.vue', import.meta.url), 'utf8')
const script = source.match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
const ast = ts.createSourceFile('management.ts', script, ts.ScriptTarget.Latest, true)
const handlers = ast.statements.filter(ts.isFunctionDeclaration).map((fn) =>
  ts.transpileModule(fn.getText(ast), { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText,
).join('\n')
const ref = (value) => ({ value })
function setup(type = 'skill', options = {}) {
  const resources = [
    { id: 'a', name: 'private A', type, owner_preset_id: 'original' },
    { id: 'b', name: 'linked B', type },
    { id: 'c', name: 'private C', type, owner_preset_id: 'original' },
    { id: 'd', name: 'linked D', type },
  ]
  const calls = [], events = [], messages = []
  const context = {
    props: { visible: true, presetId: 'original', label: type, resources },
    candidates: ref([]), selectedIds: ref([]), errors: ref({}), batchPresetId: ref(''), batchLabel: ref(''),
    confirmationVisible: ref(false), pending: ref([]), processing: ref(false),
    emit: (...args) => events.push(args),
    deletePrivateResource: async (preset, id) => { calls.push(['delete', preset, id]); await options.remove?.(id) },
    unlinkResources: async (preset, ids) => { calls.push(['unlink', preset, [...ids]]); await options.unlink?.(ids) },
    ElMessage: { warning: (m) => messages.push(m), success: (m) => messages.push(m) },
  }
  runInNewContext(handlers, context)
  context.openManagement()
  return { context, calls, events, messages }
}
for (const type of ['skill', 'mdconfig', 'config', 'prompt']) {
  test(`${type}: selection starts empty; confirmation snapshots the complete mixed list without requests`, async () => {
    const p = setup(type)
    assert.equal(p.context.selectedIds.value.length, 0)
    p.context.requestRemoval()
    assert.equal(p.context.confirmationVisible.value, false)
    p.context.toggleAll(true)
    p.context.requestRemoval()
    assert.equal(p.context.pending.value.length, 4)
    assert.equal(p.calls.length, 0)
    p.context.cancelConfirmation()
    await p.context.confirmRemoval()
    assert.equal(p.calls.length, 0)
  })
  test(`${type}: deletes only selected private items and unlinks selected global items once`, async () => {
    const p = setup(type)
    p.context.selectedIds.value = ['a', 'b', 'd']
    p.context.requestRemoval()
    await p.context.confirmRemoval()
    assert.deepEqual(p.calls, [['delete', 'original', 'a'], ['unlink', 'original', ['b', 'd']]])
    assert.deepEqual(Array.from(p.context.candidates.value, (r) => r.id), ['c'])
    assert.equal(p.context.selectedIds.value.length, 0)
    assert.deepEqual(p.events, [['success', 'original']])
  })
}

test('per-item deletion failure does not stop other private items or grouped unlink; retry skips successes', async () => {
  let fail = true
  const p = setup('config', { remove: async (id) => { if (fail && id === 'a') throw new Error('disk blocked') } })
  p.context.toggleAll(true)
  p.context.requestRemoval()
  await p.context.confirmRemoval()
  assert.deepEqual(Array.from(p.context.selectedIds.value), ['a'])
  assert.equal(p.context.errors.value.a, 'disk blocked')
  fail = false
  p.context.requestRemoval()
  await p.context.confirmRemoval()
  assert.deepEqual(p.calls.map((c) => c[0] === 'delete' ? c[2] : c[2].join(',')), ['a', 'c', 'b,d', 'a'])
})

test('failed grouped unlink retains all linked selections and permits retry without deleting private successes again', async () => {
  let fail = true
  const p = setup('prompt', { unlink: async () => { if (fail) throw new Error('metadata blocked') } })
  p.context.toggleAll(true)
  p.context.requestRemoval()
  await p.context.confirmRemoval()
  assert.deepEqual(Array.from(p.context.selectedIds.value), ['b', 'd'])
  assert.equal(p.context.errors.value.b, 'metadata blocked')
  assert.equal(p.context.errors.value.d, 'metadata blocked')
  fail = false
  p.context.requestRemoval()
  await p.context.confirmRemoval()
  assert.equal(p.calls.filter((c) => c[0] === 'delete').length, 2)
  assert.equal(p.context.selectedIds.value.length, 0)
})

test('preset switches during a request never redirect the remaining mutations', async () => {
  const p = setup('skill', { remove: async () => { p.context.props.presetId = 'new-preset' } })
  p.context.toggleAll(true)
  p.context.requestRemoval()
  await p.context.confirmRemoval()
  assert.ok(p.calls.every((c) => c[1] === 'original'))
  assert.ok(p.events.some(([event, id]) => event === 'success' && id === 'original'))
  assert.ok(p.events.some(([event, visible]) => event === 'update:visible' && !visible))
})

test('processing prevents duplicate submission, selection changes and closure', async () => {
  let resume
  const gate = new Promise((resolve) => { resume = resolve })
  const p = setup('skill', { remove: () => gate })
  p.context.selectedIds.value = ['a']
  p.context.requestRemoval()
  const pending = p.context.confirmRemoval()
  await p.context.confirmRemoval()
  p.context.toggleAll(false)
  p.context.closeManagement()
  p.context.cancelConfirmation()
  assert.equal(p.context.selectedIds.value.length, 1)
  assert.equal(p.context.confirmationVisible.value, true)
  assert.equal(p.events.length, 0)
  resume()
  await pending
  assert.equal(p.calls.length, 1)
})

test('closing and reopening clears selections and errors; editing reuses existing private/view events', () => {
  const p = setup()
  p.context.toggleAll(true)
  p.context.errors.value.a = 'old error'
  p.context.closeManagement()
  p.context.openManagement()
  assert.equal(p.context.selectedIds.value.length, 0)
  assert.equal(Object.keys(p.context.errors.value).length, 0)
  p.context.editResource(p.context.candidates.value[0], false)
  p.context.editResource(p.context.candidates.value[0], true)
  p.context.editResource(p.context.candidates.value[1], true)
  assert.deepEqual(p.events.filter(([event]) => ['edit', 'editContent', 'viewContent'].includes(event)).map(([event]) => event), ['edit', 'editContent', 'viewContent'])
})

test('template exposes all/partial selection, scrollable complete confirmation, distinct destructive semantics and locked controls', () => {
  assert.match(source, /:indeterminate="indeterminate"/)
  assert.match(source, /max-h-\[50vh\] overflow-y-auto/)
  assert.match(source, /max-h-\[40vh\] overflow-y-auto/)
  assert.match(source, /v-for="resource in pending"/)
  assert.match(source, /删除私有资源.*取消关联/s)
  assert.match(source, /静态部署保留/)
  assert.match(source, /selectedIds.length === 0 \|\| processing \|\| confirmationVisible/)
  assert.doesNotMatch(source, /ElMessageBox|\/resources\//)
})
