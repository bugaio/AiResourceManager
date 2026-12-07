import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import ts from 'typescript'

// Execute the actual store with in-memory API boundaries, never the business database.
const source = readFileSync(new URL('../src/stores/preset.ts', import.meta.url), 'utf8').replace(/^import .*$/gm, '')
const code = ts.transpileModule(source.replace('export const usePresetStore', 'const usePresetStore'), {
  compilerOptions: { target: ts.ScriptTarget.ES2022 },
}).outputText
const ref = (value) => ({ value })
const deferred = () => { let resolve, reject; const promise = new Promise((a, b) => { resolve = a; reject = b }); return { promise, resolve, reject } }
function setup(listPresetResources) {
  return runInNewContext(`${code}\nusePresetStore()`, {
    ref, defineStore: (_, setup) => setup, presetApi: { listPresetResources },
  })
}

test('successful deletion removes only those IDs and invalidates a late pre-delete response', async () => {
  const old = deferred()
  const store = setup(() => old.promise)
  store.currentPresetID.value = 'p'
  store.currentPresetResources.value = [{ id: 'deleted' }, { id: 'failed' }]
  const pending = store.loadCurrentResources()
  store.removeDeletedResources(new Set(['deleted']))
  assert.deepEqual(Array.from(store.currentPresetResources.value, (r) => r.id), ['failed'])
  old.resolve([{ id: 'deleted' }, { id: 'failed' }])
  await pending
  assert.deepEqual(Array.from(store.currentPresetResources.value, (r) => r.id), ['failed'])
  assert.equal(store.resourcesLoading.value, false)
})

test('late pre-delete failure cannot empty surviving resources', async () => {
  const old = deferred()
  const store = setup(() => old.promise)
  store.currentPresetID.value = 'p'
  store.currentPresetResources.value = [{ id: 'deleted' }, { id: 'keep' }]
  const pending = store.loadCurrentResources()
  store.removeDeletedResources(new Set(['deleted']))
  old.reject(new Error('offline'))
  await pending
  assert.deepEqual(Array.from(store.currentPresetResources.value, (r) => r.id), ['keep'])
})

test('deletion during first load refreshes surviving items and ignores the older response', async () => {
  const requests = []
  const store = setup(() => { const request = deferred(); requests.push(request); return request.promise })
  store.currentPresetID.value = 'p'
  const old = store.loadCurrentResources()
  store.removeDeletedResources(new Set(['deleted']))
  const refresh = store.loadCurrentResources()
  requests[1].resolve([{ id: 'keep' }])
  await refresh
  requests[0].resolve([{ id: 'deleted' }, { id: 'keep' }])
  await old
  assert.deepEqual(Array.from(store.currentPresetResources.value, (r) => r.id), ['keep'])
})

test('post-delete refresh failure preserves the filtered same-Preset cache', async () => {
  const old = deferred(), refresh = deferred()
  let calls = 0
  const store = setup(() => ++calls === 1 ? old.promise : refresh.promise)
  store.currentPresetID.value = 'p'
  store.currentPresetResources.value = [{ id: 'deleted' }, { id: 'failed' }]
  const pending = store.loadCurrentResources()
  store.removeDeletedResources(new Set(['deleted']))
  const latest = store.loadCurrentResources()
  refresh.reject(new Error('offline'))
  await latest
  old.resolve([{ id: 'deleted' }, { id: 'failed' }])
  await pending
  assert.deepEqual(Array.from(store.currentPresetResources.value, (r) => r.id), ['failed'])
  assert.equal(store.resourcesLoading.value, false)
})

test('newer refresh and Preset switches win over delayed responses', async () => {
  const requests = []
  const store = setup(() => { const request = deferred(); requests.push(request); return request.promise })
  store.currentPresetID.value = 'a'
  const first = store.loadCurrentResources()
  store.currentPresetID.value = 'b'
  const second = store.loadCurrentResources()
  requests[1].resolve([{ id: 'b-resource' }])
  await second
  requests[0].resolve([{ id: 'a-resource' }])
  await first
  assert.equal(store.currentPresetResources.value[0].id, 'b-resource')
  const third = store.loadCurrentResources()
  await store.selectPreset(null)
  requests[2].resolve([{ id: 'b-resource' }])
  await third
  assert.equal(store.currentPresetResources.value.length, 0)
})
