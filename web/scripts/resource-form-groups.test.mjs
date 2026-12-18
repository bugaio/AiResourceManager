import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

const source = (file) => readFileSync(new URL(file, import.meta.url), 'utf8')
const plain = (value) => JSON.parse(JSON.stringify(value))

// Execute the actual Vue setup logic with controlled API and lifecycle boundaries.
function setup(file, props, modules, names) {
  const events = [], watchers = []
  const vue = {
    ref: (value) => ({ value }), reactive: (value) => value,
    computed: (get) => ({ get value() { return get() } }),
    watch: (_get, callback) => watchers.push(callback), onMounted: () => {},
  }
  const script = source(file).match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  const js = ts.transpileModule(`${script}\nglobalThis.subject = { ${names.join(', ')} }`, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  let nextId = 0
  const context = {
    exports: {}, defineProps: () => props, defineEmits: () => (...args) => events.push(args),
    crypto: { randomUUID: () => String(++nextId) },
    require: (name) => {
      if (name === 'vue') return vue
      assert.ok(name in modules, `missing mock: ${name}`)
      return modules[name]
    },
  }
  runInNewContext(js, context)
  return { ...context.subject, events, watchers }
}

function form(type = 'skill', groupId = 'current', mode = 'create') {
  const calls = [], errors = []
  const props = { visible: false, type, currentGroupId: groupId, mode, resource: { id: 'editing', name: 'old' } }
  const ui = { currentType: type }
  const groupStore = {
    groups: [], fetchGroups: async () => {},
    addResources: async (id, resources) => { calls.push(['link', id, ...resources]) },
    removeResource: async (id, resource) => { calls.push(['unlink', id, resource]) },
  }
  const api = {
    createResource: async (data) => { calls.push(['resource', plain(data)]); return { id: 'resource' } },
    updateResource: async (id, data) => { calls.push(['update', id, plain(data)]) },
  }
  const groups = { createGroup: async (data) => {
    calls.push(['group', plain(data)])
    return { id: `saved-${data.name}`, ...data }
  } }
  const state = setup('../src/components/resource/ResourceForm.vue', props, {
    '@/stores/ui': { useUiStore: () => ui }, '@/stores/group': { useGroupStore: () => groupStore },
    '@/api/resource': api, '@/api/group': groups,
    'element-plus': { ElMessage: { success: () => {}, error: (message) => errors.push(message) } },
  }, ['form', 'formRef', 'formType', 'lockedGroupId', 'draftGroups', 'createdResource', 'submitting', 'addDraftGroup', 'handleSubmit', 'handleClose'])
  state.formRef.value = { validate: async () => true, clearValidate: () => {} }
  const open = () => { props.visible = true; state.watchers[0](true) }
  const close = () => { props.visible = false; state.watchers[0](false) }
  open()
  state.form.name = 'resource name'
  return { ...state, calls, errors, props, api, groups, groupStore, ui, open, close }
}

for (const type of ['skill', 'mdconfig', 'config', 'prompt']) {
  test(`${type}: opening in a group selects and snapshots that group; all view stays unlocked`, () => {
    const state = form(type)
    assert.equal(state.lockedGroupId.value, 'current')
    assert.deepEqual(plain(state.form.groupIds), ['current'])
    state.props.currentGroupId = 'other'
    assert.equal(state.lockedGroupId.value, 'current')
    state.close()
    state.props.currentGroupId = '0'
    state.open()
    assert.equal(state.lockedGroupId.value, '')
    assert.deepEqual(plain(state.form.groupIds), [])
  })
}

test('selector stages a trimmed name without creating a group, and locked/disabled toggles are guarded', () => {
  const store = { groups: [{ id: 'current', type: 'skill' }, { id: 'wrong-type', type: 'prompt' }] }
  const props = { type: 'skill', modelValue: ['current'], drafts: [{ id: 'draft:1', name: 'local' }], lockedGroupId: 'current', disabled: false }
  const state = setup('../src/components/common/GroupSelect.vue', props, {
    '@/stores/group': { useGroupStore: () => store },
  }, ['groups', 'newGroupName', 'handleCreate', 'toggleGroup'])
  assert.deepEqual(plain(state.groups.value.map((g) => g.id)), ['current', 'draft:1'])
  state.toggleGroup('current')
  assert.equal(state.events.length, 0)
  state.newGroupName.value = '  local group  '
  state.handleCreate()
  assert.deepEqual(plain(state.events), [['create', 'local group']])
  assert.equal(store.groups.length, 2)
  assert.equal(state.newGroupName.value, '')
  props.disabled = true
  state.toggleGroup('draft:1')
  state.newGroupName.value = 'blocked'
  state.handleCreate()
  assert.equal(state.events.length, 1)
  const template = source('../src/components/common/GroupSelect.vue')
  assert.match(template, /:disabled="disabled \|\| g.id === lockedGroupId"/)
})

test('same-name groups and drafts are selected without staging duplicate names', () => {
  const props = { type: 'skill', modelValue: [], drafts: [{ id: 'draft:1', name: 'draft' }], lockedGroupId: '', disabled: false }
  const store = { groups: [{ id: 'existing', name: 'existing', type: 'skill' }] }
  const state = setup('../src/components/common/GroupSelect.vue', props, {
    '@/stores/group': { useGroupStore: () => store },
  }, ['newGroupName', 'handleCreate'])
  for (const name of ['existing', 'draft']) {
    state.newGroupName.value = `  ${name}  `
    state.handleCreate()
  }
  assert.deepEqual(plain(state.events), [
    ['update:modelValue', ['existing']], ['update:modelValue', ['draft:1']],
  ])
})

test('drafts default to selected, remain local on cancellation, and are cleared on every close/open', async () => {
  const state = form()
  state.addDraftGroup('cancelled')
  assert.equal(state.draftGroups.value.length, 1)
  assert.ok(state.form.groupIds.includes(state.draftGroups.value[0].id))
  state.handleClose()
  assert.deepEqual(plain(state.events), [['update:visible', false]])
  state.close()
  await state.handleSubmit()
  assert.equal(state.calls.length, 0)
  state.open()
  assert.equal(state.draftGroups.value.length, 0)
  assert.deepEqual(plain(state.form.groupIds), ['current'])
  assert.equal(state.calls.length, 0)
})

test('only checked drafts persist at final submit, using the opening module even after a type switch', async () => {
  const state = form()
  state.addDraftGroup('selected')
  state.addDraftGroup('unchecked')
  state.form.groupIds.pop()
  state.ui.currentType = 'prompt'
  state.props.type = 'prompt'
  await state.handleSubmit()
  assert.deepEqual(state.calls.filter(([kind]) => kind === 'group'), [['group', { name: 'selected', type: 'skill' }]])
  assert.equal(state.calls[0][1].type, 'skill')
  assert.deepEqual(state.calls.filter(([kind]) => kind === 'link'), [
    ['link', 'current', 'resource'], ['link', 'saved-selected', 'resource'],
  ])
  assert.equal(state.groupStore.groups.length, 0)
})

test('validation and duplicate submit guards prevent any early persistence or close', async () => {
  const state = form()
  let validate
  state.formRef.value.validate = () => new Promise((resolve) => { validate = resolve })
  state.addDraftGroup('draft')
  const pending = state.handleSubmit()
  await state.handleSubmit()
  state.handleClose()
  assert.equal(state.calls.length, 0)
  assert.equal(state.events.length, 0)
  validate(false)
  await pending
  assert.equal(state.calls.length, 0)
  assert.equal(state.submitting.value, false)
})

test('resource creation failure creates no groups and leaves the draft available for retry', async () => {
  const state = form()
  state.addDraftGroup('retry')
  state.api.createResource = async () => { throw new Error('resource failed') }
  await state.handleSubmit()
  assert.equal(state.calls.length, 0)
  assert.equal(state.draftGroups.value.length, 1)
  assert.deepEqual(state.errors, ['resource failed'])
})

test('partial group failure retries only unfinished drafts without recreating the resource', async () => {
  const state = form('config', '0')
  state.addDraftGroup('first')
  state.addDraftGroup('second')
  const original = state.groups.createGroup
  let fail = true
  state.groups.createGroup = async (data) => {
    if (data.name === 'second' && fail) { fail = false; throw new Error('group failed') }
    return original(data)
  }
  await state.handleSubmit()
  assert.equal(state.createdResource.value.id, 'resource')
  assert.equal(state.draftGroups.value.length, 1)
  assert.deepEqual(state.errors, ['group failed'])
  await state.handleSubmit()
  assert.equal(state.calls.filter(([kind]) => kind === 'resource').length, 1)
  assert.deepEqual(state.calls.filter(([kind]) => kind === 'group').map(([, data]) => data.name), ['first', 'second'])
  assert.deepEqual(state.calls.filter(([kind]) => kind === 'link').map(([, id]) => id), ['saved-first', 'saved-second'])
})

test('association failure retries unfinished links and honours selection/name changes without duplicate creation', async () => {
  const state = form()
  state.addDraftGroup('new')
  state.form.groupIds.push('existing')
  const link = state.groupStore.addResources
  let fail = true
  state.groupStore.addResources = async (id, resources) => {
    if (id === 'existing' && fail) { fail = false; throw new Error('link failed') }
    return link(id, resources)
  }
  await state.handleSubmit()
  state.form.name = 'edited after failure'
  state.form.groupIds = state.form.groupIds.filter((id) => id !== 'saved-new')
  await state.handleSubmit()
  assert.equal(state.calls.filter(([kind]) => kind === 'resource').length, 1)
  assert.equal(state.calls.filter(([kind]) => kind === 'group').length, 1)
  assert.equal(state.calls.filter(([kind, id]) => kind === 'link' && id === 'current').length, 1)
  assert.ok(state.calls.some(([kind, id]) => kind === 'unlink' && id === 'saved-new'))
  assert.ok(state.calls.some(([kind, , data]) => kind === 'update' && data.name === 'edited after failure'))
})

test('edit mode updates only, and all module panels pass their own type and group to the shared form', async () => {
  const state = form('prompt', 'current', 'edit')
  assert.equal(state.lockedGroupId.value, '')
  await state.handleSubmit()
  assert.deepEqual(state.calls.map(([kind]) => kind), ['update'])
  const panel = source('../src/components/resource/ResourcePanel.vue')
  assert.match(panel, /:type="props.type"\s+:current-group-id="state.currentGroupId"/)
  const component = source('../src/components/resource/ResourceForm.vue')
  assert.match(component, /v-if="mode === 'create'" :label="folderScopeActive \? '导入到分组（可多选）' : '分组（可选）'"/)
  assert.match(component, /<GroupSelect\s+v-if="visible"/)
})
