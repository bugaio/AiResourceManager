import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

function uiStore(storage = new Map()) {
  const exports = {}
  const code = ts.transpileModule(readFileSync(new URL('../src/stores/ui.ts', import.meta.url), 'utf8'), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  runInNewContext(code, {
    exports,
    require: (name) => name === 'pinia' ? { defineStore: (_id, setup) => setup } : { ref: (value) => ({ value }) },
    localStorage: { getItem: (key) => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) },
    window: { matchMedia: () => ({ matches: false }) },
    document: { documentElement: { classList: { add() {}, remove() {} } } },
  })
  return exports.useUiStore()
}

test('folders default collapsed and click state persists per module across reload', () => {
  const storage = new Map()
  let ui = uiStore(storage)
  for (const type of ['skill', 'mdconfig', 'config', 'prompt', 'preset']) assert.equal(ui.isFolderExpanded(type, 'f'), false)
  ui.toggleFolder('skill', 'f')
  assert.equal(ui.isFolderExpanded('skill', 'f'), true)
  assert.equal(ui.isFolderExpanded('preset', 'f'), false)
  ui = uiStore(storage)
  assert.equal(ui.isFolderExpanded('skill', 'f'), true)
  assert.equal(ui.isFolderExpanded('skill', 'new'), false)
  ui.toggleFolder('skill', 'f')
  assert.equal(uiStore(storage).isFolderExpanded('skill', 'f'), false)
})

test('corrupt stored expansion state falls back to collapsed', () => {
  for (const value of ['{', 'null', '[]', '"text"', '{"skill":"f"}', '{"skill":[3]}']) {
    const ui = uiStore(new Map([['expandedFolderIDs', value]]))
    assert.equal(ui.isFolderExpanded('skill', 'f'), false)
    ui.toggleFolder('skill', 'f')
    assert.equal(ui.isFolderExpanded('skill', 'f'), true)
  }
})

test('folder changes preserve moved selections and clear only deleted group or preset selections', async () => {
  for (const kind of ['group', 'preset']) {
    const file = kind === 'group' ? '../src/components/sidebar/GroupList.vue' : '../src/components/preset/PresetSidebar.vue'
    const source = readFileSync(new URL(file, import.meta.url), 'utf8').match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
    const ast = ts.createSourceFile('sidebar.ts', source, ts.ScriptTarget.Latest, true)
    const declaration = ast.statements.find((node) => ts.isFunctionDeclaration(node) && node.name?.text === 'handleFolderChange')
    let present = true, resets = 0, targets = 0
    const resourceStore = { currentGroupId: 'selected', setGroupId(id) { resets++; this.currentGroupId = id } }
    const groupStore = { groups: [], fetchGroups: async () => { groupStore.groups = present ? [{ id: 'selected' }] : [] } }
    const presetStore = { currentPresetID: 'selected', currentPreset: {}, fetchPresets: async () => { presetStore.currentPreset = present ? {} : null }, selectPreset: async (id) => { resets++; presetStore.currentPresetID = id } }
    const context = { groupStore, resourceStore, presetStore, useDeployStore: () => ({ fetchTargets: () => { targets++ } }) }
    runInNewContext(ts.transpileModule(declaration.getText(ast), { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText, context)
    await context.handleFolderChange()
    assert.equal(resets, 0)
    present = false
    await context.handleFolderChange()
    assert.equal(resets, 1)
    if (kind === 'group') { assert.equal(resourceStore.currentGroupId, '0'); assert.equal(targets, 2) }
    else assert.equal(presetStore.currentPresetID, null)
  }
})

function deleteHandler(context) {
  const source = readFileSync(new URL('../src/components/sidebar/FolderList.vue', import.meta.url), 'utf8').match(/<script[^>]*>([\s\S]*?)<\/script>/)[1]
  const ast = ts.createSourceFile('FolderList.ts', source, ts.ScriptTarget.Latest, true)
  const declaration = ast.statements.find((node) => ts.isFunctionDeclaration(node) && node.name?.text === 'confirmDeleteFolder')
  runInNewContext(ts.transpileModule(declaration.getText(ast), { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText, context)
}

for (const type of ['skill', 'mdconfig', 'config', 'prompt', 'preset']) {
  test(`${type}: nonempty delete needs two confirmations, cancellation has no writes, errors refresh for retry`, async () => {
    let cancelAt = 0, confirmations = [], deletes = [], refreshes = 0, changes = 0, fail = false
    const errors = [], success = []
    const context = {
      deletingFolders: { value: new Set() },
      ElMessageBox: { confirm: async (message) => { confirmations.push(message); if (confirmations.length === cancelAt) throw new Error('cancel') } },
      api: {
        folderDeletePreview: async () => ({ folder: { type }, groups: [{ id: 'a' }, { id: 'b' }] }),
        deleteFolder: async (id, ids) => { deletes.push({ id, ids: [...ids] }); if (fail) throw new Error('cleanup failure') },
      },
      ElMessage: { error: (message) => errors.push(message), success: (message) => success.push(message) },
      fetchFolders: async () => { refreshes++ }, emit: () => { changes++ },
    }
    deleteHandler(context)
    for (cancelAt of [1, 2]) {
      confirmations = []
      await context.confirmDeleteFolder({ id: 'f', name: 'folder' })
      assert.equal(deletes.length, 0)
      assert.equal(refreshes, 0)
    }
    cancelAt = 0; confirmations = []
    await context.confirmDeleteFolder({ id: 'f', name: 'folder' })
    assert.equal(confirmations.length, 2)
    assert.match(confirmations[1], /2/)
    assert.match(confirmations[1], /内部全部分组/)
    assert.equal(deletes[0].id, 'f')
    assert.deepEqual(deletes[0].ids, ['a', 'b'])
    assert.equal(changes, 1)
    fail = true
    await context.confirmDeleteFolder({ id: 'f', name: 'folder' })
    assert.deepEqual(errors, ['cleanup failure'])
    assert.equal(success.length, 1)
    assert.equal(refreshes, 2)
    assert.equal(context.deletingFolders.value.size, 0)
  })
}

test('empty folder needs one confirmation and duplicate deletion is blocked', async () => {
  let confirmations = 0, writes = 0
  let resolve
  const pending = new Promise((done) => { resolve = done })
  const context = {
    deletingFolders: { value: new Set() },
    ElMessageBox: { confirm: async () => { confirmations++; await pending } },
    api: { folderDeletePreview: async () => ({ folder: { type: 'skill' }, groups: [] }), deleteFolder: async () => { writes++ } },
    ElMessage: { error: assert.fail, success() {} }, fetchFolders: async () => {}, emit() {},
  }
  deleteHandler(context)
  const first = context.confirmDeleteFolder({ id: 'f', name: 'folder' })
  await context.confirmDeleteFolder({ id: 'f', name: 'folder' })
  assert.equal(confirmations, 1)
  resolve(); await first
  assert.equal(writes, 1)
})

test('a delayed folder response cannot overwrite a newer module or request', async () => {
  const source = readFileSync(new URL('../src/components/sidebar/FolderList.vue', import.meta.url), 'utf8').match(/<script[^>]*>([\s\S]*?)<\/script>/)[1]
  const ast = ts.createSourceFile('FolderList.ts', source, ts.ScriptTarget.Latest, true)
  const declaration = ast.statements.find((node) => ts.isFunctionDeclaration(node) && node.name?.text === 'fetchFolders')
  const pending = []
  const context = {
    props: { type: 'skill' }, folders: { value: [] }, fetchVersion: 0,
    api: { listFolders: (type) => new Promise((resolve) => pending.push({ type, resolve })) },
    ElMessage: { error: (message) => assert.fail(message) },
  }
  runInNewContext(ts.transpileModule(declaration.getText(ast), { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText, context)
  const old = context.fetchFolders()
  context.props.type = 'preset'
  const current = context.fetchFolders()
  pending[1].resolve([{ id: 'preset' }])
  await current
  pending[0].resolve([{ id: 'skill' }])
  await old
  assert.equal(context.folders.value[0].id, 'preset')
})
