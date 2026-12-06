import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

function handlers(context, names) {
  const source = readFileSync(new URL('../src/components/sidebar/FolderList.vue', import.meta.url), 'utf8').match(/<script[^>]*>([\s\S]*?)<\/script>/)[1]
  const ast = ts.createSourceFile('FolderList.ts', source, ts.ScriptTarget.Latest, true)
  const code = names.map((name) => ast.statements.find((node) => ts.isFunctionDeclaration(node) && node.name?.text === name).getText(ast)).join('\n')
  runInNewContext(ts.transpileModule(code, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText, context)
}
test('all resource modules use compact create dropdown and a separate guarded naming dialog', async () => {
  const source = readFileSync(new URL('../src/components/layout/Sidebar.vue', import.meta.url), 'utf8')
  assert.equal(source.includes('<el-popover'), false)
  assert.match(source, /el-dropdown-item command="group"/)
  assert.match(source, /el-dropdown-item command="folder"/)
  assert.match(source, /el-dialog v-model="showCreateDialog"/)
  const script = source.match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  const ast = ts.createSourceFile('Sidebar.ts', script, ts.ScriptTarget.Latest, true)
  const code = ['handleCreateCommand', 'handleCreateGroup'].map((name) => ast.statements.find((node) => ts.isFunctionDeclaration(node) && node.name?.text === name).getText(ast)).join('\n')
  let folders = 0, requests = 0, reject
  const c = { groupList: { value: { createFolder: () => { folders++ } } }, newGroupName: { value: '' }, showCreateDialog: { value: false }, creatingGroup: { value: false }, ElMessage: { error() {}, success() {} }, groupStore: { createGroup: () => { requests++; return new Promise((_ok, fail) => { reject = fail }) } } }
  runInNewContext(ts.transpileModule(code, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText, c)
  c.handleCreateCommand('folder'); assert.equal(folders, 1); assert.equal(requests, 0)
  c.handleCreateCommand('group'); assert.equal(c.showCreateDialog.value, true)
  c.newGroupName.value = '  '
  await c.handleCreateGroup(); assert.equal(requests, 0)
  c.newGroupName.value = 'retry'
  const first = c.handleCreateGroup(); await c.handleCreateGroup(); assert.equal(requests, 1)
  reject(new Error('failed')); await first
  assert.equal(c.newGroupName.value, 'retry'); assert.equal(c.showCreateDialog.value, true); assert.equal(c.creatingGroup.value, false)
})

const copy = (value) => JSON.parse(JSON.stringify(value))
function setup(type = 'skill') {
  const root = [{ kind: 'item', id: 'a' }, { kind: 'folder', id: 'folder' }, { kind: 'item', id: 'b' }]
  const child = [{ kind: 'item', id: 'child-a' }, { kind: 'item', id: 'child-b' }]
  const calls = [], errors = []
  const c = {
    props: { type }, sorting: { value: false }, dragged: { value: null }, dropLine: { value: '' },
    orderVersion: 0, mounted: true, rootEntries: { value: root }, childEntries: () => child,
    api: { saveFolderOrder: async (...args) => { calls.push(copy(args)) } },
    fetchFolders: async () => { c.refreshes++ }, emit: () => { c.changed++ }, refreshes: 0, changed: 0,
    ElMessage: { error: (message) => errors.push(message) },
  }
  handlers(c, ['entryKey', 'clearDrag', 'startDrag', 'allowDrop', 'siblings', 'persistOrder', 'dropEntry', 'keyboardMove', 'compareEntries'])
  return { c, calls, errors, root, child }
}
function dragEvent(y = 5) {
  return { prevented: false, preventDefault() { this.prevented = true }, clientY: y,
    currentTarget: { getBoundingClientRect: () => ({ top: 0, height: 20 }), closest: () => ({}) },
    dataTransfer: { setData() {}, setDragImage() {} },
  }
}
for (const type of ['skill', 'mdconfig', 'config', 'prompt', 'preset']) {
  test(`${type}: native drag persists mixed root order and child order without mutating source arrays`, async () => {
    const { c, calls, root, child } = setup(type)
    c.startDrag(dragEvent(), '', root[2])
    const over = dragEvent(2)
    c.allowDrop(over, '', root[0]); assert.equal(over.prevented, true)
    await c.dropEntry(dragEvent(), '', root[0])
    assert.deepEqual(calls[0], [type, '', [{ kind: 'item', id: 'b' }, { kind: 'item', id: 'a' }, { kind: 'folder', id: 'folder' }]])
    assert.deepEqual(root.map((item) => item.id), ['a', 'folder', 'b'])
    c.startDrag(dragEvent(), 'folder', child[0])
    c.allowDrop(dragEvent(19), 'folder', child[1])
    await c.dropEntry(dragEvent(), 'folder', child[1])
    assert.deepEqual(calls[1], [type, 'folder', [{ kind: 'item', id: 'child-b' }, { kind: 'item', id: 'child-a' }]])
    assert.deepEqual(child.map((item) => item.id), ['child-a', 'child-b'])
    assert.equal(c.changed, 2)
  })
}
test('cross-directory, switched-module, self drops, and duplicate saves never submit', async () => {
  const { c, root, calls } = setup()
  c.startDrag(dragEvent(), '', root[0])
  const over = dragEvent(); c.allowDrop(over, 'folder', { kind: 'item', id: 'child-a' })
  assert.equal(over.prevented, false)
  await c.dropEntry(dragEvent(), 'folder', { kind: 'item', id: 'child-a' })
  c.startDrag(dragEvent(), '', root[0]); c.props.type = 'prompt'
  await c.dropEntry(dragEvent(), '', root[1])
  c.props.type = 'skill'; c.startDrag(dragEvent(), '', root[0])
  await c.dropEntry(dragEvent(), '', root[0])
  c.sorting.value = true
  await c.persistOrder('', root)
  assert.equal(calls.length, 0)
})
test('failed save refreshes server state; late request never refreshes a switched or unmounted view', async () => {
  const { c, errors, root } = setup()
  c.api.saveFolderOrder = async () => { throw new Error('stale list') }
  await c.persistOrder('', root)
  assert.deepEqual(errors, ['stale list']); assert.equal(c.refreshes, 1); assert.equal(c.changed, 1)
  let resolve
  c.api.saveFolderOrder = () => new Promise((done) => { resolve = done })
  const saving = c.persistOrder('', root)
  assert.equal(c.sorting.value, true)
  c.props.type = 'preset'; c.orderVersion++; c.sorting.value = false
  resolve(); await saving
  assert.equal(c.refreshes, 1); assert.equal(c.changed, 1)
})
test('switching modules while refresh is pending cannot emit or unlock a newer save', async () => {
  const { c, root } = setup()
  let resolve, entered
  const refreshing = new Promise((done) => { entered = done })
  c.fetchFolders = () => new Promise((done) => { resolve = done; entered() })
  const saving = c.persistOrder('', root)
  await refreshing
  c.props.type = 'preset'; c.orderVersion++; c.sorting.value = true
  resolve(); await saving
  assert.equal(c.changed, 0)
  assert.equal(c.sorting.value, true)
})

test('keyboard handles support first/last moves and stable fallback for equal ranks', async () => {
  const { c, root, calls } = setup()
  await c.keyboardMove({ key: 'ArrowUp', preventDefault() {} }, '', root[1])
  assert.deepEqual(calls[0][2].map((entry) => entry.id), ['folder', 'a', 'b'])
  await c.keyboardMove({ key: 'ArrowUp', preventDefault() {} }, '', root[0])
  assert.equal(calls.length, 1)
  const entries = [{ kind: 'item', id: 'z', sort_order: 0 }, { kind: 'folder', id: 'a', sort_order: 0 }, { kind: 'item', id: 'b', sort_order: -1 }]
  entries.sort(c.compareEntries)
  assert.deepEqual(entries.map((entry) => entry.id), ['b', 'a', 'z'])
})
