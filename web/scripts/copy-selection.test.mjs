import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

const ref = value => ({ value })
function dialog(props, api) {
  const source = readFileSync(new URL('../src/components/common/CopyContainerDialog.vue', import.meta.url), 'utf8').match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  const exports = {}, events = [], errors = []
  let refresh
  const modules = {
    vue: { ref, computed: fn => ({ get value() { return fn() } }), watch: (_source, callback) => { refresh = callback } },
    'element-plus': { ElMessage: { error: value => errors.push(value) } },
    '@/api/resource': { fetchResources: api.fetchResources },
    '@/api/preset': { listPresetResources: api.listPresetResources },
  }
  const code = source + '\nObject.assign(exports, { name, resources, selected, loading, failed, submitting, columns, toggleAll, count, confirmCopy });'
  runInNewContext(ts.transpileModule(code, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText,
    { exports, require: name => modules[name], defineProps: () => props, defineEmits: () => (...args) => events.push(args) })
  return { ...exports, refresh: () => refresh(), events, errors }
}

test('group copy loads all resource pages, defaults to all, and submits exact chosen IDs once', async () => {
  const pages = [], calls = []
  let finish
  const pending = new Promise(resolve => { finish = resolve })
  const d = dialog({ modelValue: true, source: { id: 'g', type: 'skill', name: '源' }, copy: data => { calls.push(data); return pending } }, {
    fetchResources: async params => { pages.push(params); return { list: Array.from({ length: params.page === 1 ? 100 : 1 }, (_, i) => ({ id: String((params.page - 1) * 100 + i), type: 'skill' })), total: 101 } },
  })
  await d.refresh()
  assert.equal(pages.length, 2)
  assert.ok(pages.every(p => p.group_id === 'g' && p.page_size === 100 && !p.search))
  assert.equal(d.name.value, '源-copy')
  assert.equal(d.selected.value.length, 101)
  d.selected.value = ['100']
  const first = d.confirmCopy()
  await d.confirmCopy()
  assert.equal(calls.length, 1)
  assert.deepEqual(JSON.parse(JSON.stringify(calls[0])), { name: '源-copy', resource_ids: ['100'] })
  finish()
  await first
  assert.deepEqual(d.events, [['update:modelValue', false]])
})

test('preset columns have independent all/partial selection and allow empty selection', async () => {
  const calls = []
  const d = dialog({ modelValue: true, source: { id: 'p', name: '预设' }, copy: async data => calls.push(data) }, {
    listPresetResources: async () => [{ id: 's1', type: 'skill' }, { id: 's2', type: 'skill' }, { id: 'p1', type: 'prompt' }],
  })
  await d.refresh()
  assert.deepEqual(Array.from(d.columns.value, c => c.type), ['skill', 'prompt'])
  const skills = d.columns.value[0].resources
  d.toggleAll(skills, false)
  assert.deepEqual(Array.from(d.selected.value), ['p1'])
  d.selected.value.push('s1')
  assert.equal(d.count(skills), 1)
  d.toggleAll(skills, true)
  assert.equal(d.selected.value.length, 3)
  d.selected.value = []
  await d.confirmCopy()
  assert.deepEqual(Array.from(calls[0].resource_ids), [])
})

test('immediate success blocks further clicks through closure animation and resets on reopening', async () => {
  const calls = []
  const props = { modelValue: true, source: { id: 'p', name: '预设' }, copy: async data => calls.push(data) }
  const d = dialog(props, { listPresetResources: async () => [] })
  await d.refresh()
  await d.confirmCopy()
  await d.confirmCopy()
  assert.equal(calls.length, 1, 'success stays latched even before the parent closes the dialog')
  props.modelValue = false
  await d.refresh()
  props.modelValue = true
  await d.refresh()
  await d.confirmCopy()
  assert.equal(calls.length, 2)
})

test('submission errors unlock the dialog for retry', async () => {
  let calls = 0
  const d = dialog({ modelValue: true, source: { id: 'p', name: '预设' }, copy: async () => { if (++calls === 1) throw new Error('retry') } }, {
    listPresetResources: async () => [],
  })
  await d.refresh()
  await d.confirmCopy()
  await d.confirmCopy()
  assert.equal(calls, 2)
  assert.equal(d.errors.length, 1)
  assert.equal(d.events.length, 1)
})

test('failed loading cannot submit and stale responses cannot replace a newer source', async () => {
  let oldResolve
  const props = { modelValue: true, source: { id: 'old', name: '旧' }, copy: async () => assert.fail('must not submit') }
  const d = dialog(props, { listPresetResources: id => id === 'old' ? new Promise(resolve => { oldResolve = resolve }) : Promise.reject(new Error('failed')) })
  const old = d.refresh()
  props.source = { id: 'new', name: '新' }
  await d.refresh()
  oldResolve([{ id: 'stale', type: 'skill' }])
  await old
  assert.equal(d.failed.value, true)
  assert.equal(d.resources.value.length, 0)
  assert.equal(d.name.value, '新-copy')
  await d.confirmCopy()
})
