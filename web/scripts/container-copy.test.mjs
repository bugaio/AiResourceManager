import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

const ref = (value) => ({ value })
const deferred = () => {
  let resolve, reject
  const promise = new Promise((ok, fail) => { resolve = ok; reject = fail })
  return { promise, resolve, reject }
}

function load(file, modules) {
  const source = readFileSync(new URL(file, import.meta.url), 'utf8')
  const js = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText
  const exports = {}
  runInNewContext(js, { exports, require: (name) => {
    assert.ok(name in modules, `missing mock: ${name}`)
    return modules[name]
  } })
  return exports
}

function groupStore(api) {
  const ui = { currentType: 'skill' }
  const exports = load('../src/stores/group.ts', {
    pinia: { defineStore: (_id, setup) => setup }, vue: { ref, watch: () => {} },
    '@/api/group': api, '@/api/resource': { fetchResources: async () => ({ total: 3 }) },
    './ui': { useUiStore: () => ui }, './deploy': { useDeployStore: () => ({}) },
  })
  return { store: exports.useGroupStore(), ui }
}

test('group list loads every page and makes a copied group visible beyond the first 100', async () => {
  const pages = []
  const list = Array.from({ length: 103 }, (_, i) => ({ id: String(i), type: 'skill' }))
  const { store } = groupStore({
    fetchGroups: async (params) => { pages.push(params.page); return { list: list.slice((params.page - 1) * 100, params.page * 100), total: list.length } },
    copyGroup: async () => ({ id: 'new', name: 'source-copy', type: 'skill', resource_count: 2 }),
  })
  const copied = await store.copyGroup('source')
  assert.equal(copied.name, 'source-copy')
  assert.equal(store.groups.value.length, 104)
  assert.ok(store.groups.value.some((g) => g.id === copied.id))
  assert.deepEqual(pages, [1, 2])
})

test('type changes and out-of-order requests cannot overwrite the current group list', async () => {
  const pending = []
  const { store, ui } = groupStore({ fetchGroups: (params) => { const d = deferred(); pending.push({ ...d, params }); return d.promise } })
  const old = store.fetchGroups()
  ui.currentType = 'prompt'
  const current = store.fetchGroups()
  pending[1].resolve({ list: [{ id: 'prompt', type: 'prompt' }], total: 1 })
  await current
  pending[0].resolve({ list: [{ id: 'skill', type: 'skill' }], total: 1 })
  await old
  assert.equal(store.groups.value[0].id, 'prompt')
  assert.equal(store.loading.value, false)
})

test('copy completing after a type switch never appends the source type to the new list', async () => {
  const d = deferred()
  const { store, ui } = groupStore({
    copyGroup: () => d.promise,
    fetchGroups: async () => ({ list: [{ id: 'current', type: 'prompt' }], total: 1 }),
  })
  const copying = store.copyGroup('source')
  ui.currentType = 'prompt'
  d.resolve({ id: 'copied-skill', type: 'skill' })
  await copying
  assert.equal(store.groups.value.length, 1)
  assert.equal(store.groups.value[0].id, 'current')
})

function handler(file, names, context) {
  const source = readFileSync(new URL(file, import.meta.url), 'utf8').match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  const ast = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true)
  const code = names.map((name) => {
    const fn = ast.statements.find((node) => ts.isFunctionDeclaration(node) && node.name?.text === name)
    assert.ok(fn, `missing handler: ${name}`)
    return fn.getText(ast)
  }).join('\n')
  runInNewContext(ts.transpileModule(code, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText, context)
}

for (const kind of ['group', 'preset']) {
  test(`${kind} menu copy prevents duplicate submissions and unlocks after a failure for retry`, async () => {
    const pending = [], errors = [], successes = []
    const api = () => { const d = deferred(); pending.push(d); return d.promise }
    const context = { ElMessage: { success: (msg) => successes.push(msg), error: (msg) => errors.push(msg) }, copyTarget: ref(null), showCopyDialog: ref(false) }
    const method = kind === 'group' ? 'handleCopy' : 'handleCopyPreset'
    if (kind === 'group') {
      Object.assign(context, { copyingGroups: ref(new Set()), groupStore: { copyGroup: api } })
      handler('../src/components/sidebar/GroupList.vue', [method, 'confirmCopy'], context)
    } else {
      Object.assign(context, { copyingPresets: ref(new Set()), presetStore: { copyPreset: api } })
      handler('../src/components/preset/PresetSidebar.vue', [method, 'confirmCopy'], context)
    }
    const target = { id: 'source', name: '源' }
    context[method](target)
    assert.equal(pending.length, 0, 'menu only opens selection dialog')
    assert.equal(context.showCopyDialog.value, true)
    const data = { name: '源-copy', resource_ids: ['selected'] }
    const first = context.confirmCopy(data)
    await context.confirmCopy(data)
    assert.equal(pending.length, 1)
    pending[0].reject(new Error('名称已存在'))
    await assert.rejects(first, /名称已存在/)
    const retry = context.confirmCopy(data)
    pending[1].resolve({ name: '源-copy' })
    await retry
    assert.equal(pending.length, 2)
    assert.deepEqual(successes, ['已复制为「源-copy」'])
  })
}

test('menus invoke the actual copy handlers and remain disabled during submission', () => {
  const item = readFileSync(new URL('../src/components/sidebar/GroupItem.vue', import.meta.url), 'utf8')
  assert.match(item, /command="copy" :disabled="copying"/)
  const events = []
  const context = { props: { group: { id: 'g' }, copying: false }, emit: (...args) => events.push(args) }
  handler('../src/components/sidebar/GroupItem.vue', ['handleCommand'], context)
  context.handleCommand('copy')
  assert.equal(events[0][0], 'copy')
  context.props.copying = true
  context.handleCommand('copy')
  assert.equal(events.length, 1)
  const sidebar = readFileSync(new URL('../src/components/preset/PresetSidebar.vue', import.meta.url), 'utf8')
  assert.match(sidebar, /command="copy" :disabled="copyingPresets.has\(p.id\)"/)
  const calls = []
  const pcontext = { copyingPresets: ref(new Set()), handleCopyPreset: (p) => calls.push(p) }
  handler('../src/components/preset/PresetSidebar.vue', ['handlePresetCommand'], pcontext)
  pcontext.handlePresetCommand('copy', { id: 'p' })
  assert.equal(calls.length, 1)
  pcontext.copyingPresets.value.add('p')
  pcontext.handlePresetCommand('copy', { id: 'p' })
  assert.equal(calls.length, 1)
})

test('copy API endpoints preserve legacy calls and forward explicit selection including empty arrays', async () => {
  const calls = []
  const request = { post: async (path, body) => { calls.push({ path, body }); return {} } }
  for (const [file, method] of [['group', 'copyGroup'], ['preset', 'copyPreset']]) {
    const api = load(`../src/api/${file}.ts`, { './request': { default: request } })
    await api[method]('source')
    const selection = { name: '自定义', resource_ids: [] }
    await api[method]('source', selection)
    assert.equal(calls.at(-2).body, undefined)
    assert.equal(calls.at(-1).body, selection)
    assert.equal(calls.at(-1).path, `/${file === 'group' ? 'groups' : 'presets'}/source/copy`)
  }
})
