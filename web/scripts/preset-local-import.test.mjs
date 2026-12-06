import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

// Execute the real SFC scripts with only Vue and API boundaries replaced.
const compile = (source) => ts.transpileModule(source, {
  compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
}).outputText
const parser = { exports: {} }
runInNewContext(compile(readFileSync(new URL('../src/utils/frontmatter.ts', import.meta.url), 'utf8')), parser)
const ref = (value) => ({ value })
const computed = (input) => typeof input === 'function' ? { get value() { return input() } }
  : { get value() { return input.get() }, set value(value) { input.set(value) } }
function setup(component, names, overrides = {}) {
  const source = readFileSync(new URL(`../src/components/${component}.vue`, import.meta.url), 'utf8')
  const script = source.match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  const ast = ts.createSourceFile('component.ts', script, ts.ScriptTarget.Latest, true)
  const statements = ast.statements.filter(node => !ts.isImportDeclaration(node)).map(node => node.getText(ast)).join('\n')
  const events = [], calls = [], messages = [], watchers = [], unmount = []
  const props = { visible: false, presetID: 'target', type: 'skill', files: [], excludedSourceIds: [], existingNames: [], ...overrides.props }
  const api = (name) => async (...args) => {
    calls.push([name, ...args])
    return overrides[name] ? overrides[name](...args) : name === 'fetchResources' ? { list: [] }
      : ['listPresets', 'listPresetResources'].includes(name) ? []
      : { id: `${name}-${args[1]?.name}`, ...args[1] }
  }
  const context = {
    ref, computed, reactive: value => value,
    watch: (source, handler, options = {}) => {
      watchers.push({ source, handler, options })
      if (options.immediate) handler(typeof source === 'function' ? source() : source.value)
    },
    onBeforeUnmount: handler => unmount.push(handler),
    defineProps: () => props, defineEmits: () => (...args) => events.push(args),
    ElMessage: Object.fromEntries(['error', 'success', 'warning'].map(key => [key, message => messages.push([key, message])])),
    parseFrontmatter: parser.exports.parseFrontmatter,
    ...Object.fromEntries(['fetchResources', 'importBegin', 'importEnd', 'importSkill', 'importMdConfig',
      'importPrivateSkill', 'importPrivateMdConfig', 'createPrivateResource', 'linkResources',
      'listPresetResources', 'listPresets', 'checkPresetConfigConflicts'].map(name => [name, api(name)])),
    setTimeout, clearTimeout,
  }
  const state = runInNewContext(`${compile(statements)}\n({${names.join(',')}})`, context)
  return { state, props, events, calls, messages, watchers, unmount, source }
}
const flush = () => new Promise(resolve => setImmediate(resolve))
const file = (path, text) => ({ webkitRelativePath: path, text: typeof text === 'function' ? text : async () => text })
const skillFiles = (name = 'example') => [file(`root/${name}/SKILL.md`, `---\nname: ${name}\ndescription: sample\n---\nbody`), file(`root/${name}/assets/icon.bin`, '\0binary')]
const mdFiles = (name = 'example') => [file(`root/${name}.MD`, `---\nname: ${name}\n---\nbody`)]

for (const [type, component, files] of [
  ['skill', 'resource/ImportSkillDialog', skillFiles], ['mdconfig', 'resource/ImportAgentDialog', mdFiles],
]) {
  test(`${type}: immediate scan uses private names, blocks all batch duplicates and emits files without writes`, async () => {
    const source = [...files('taken'), ...files('ok'), ...files('dupe'), ...files('dupe')]
    // Skill candidates are grouped by subfolder, so distinct folders must supply the duplicate name.
    if (type === 'skill') source[source.length - 2] = file('root/another/SKILL.md', '---\nname: dupe\n---\nbody')
    const p = setup(component, ['items', 'loading', 'handleImport', 'checkedItems', 'isIndeterminate', 'handleSelectAll'], {
      props: { visible: true, draftMode: true, files: source, existingNames: ['taken'] },
    })
    await flush()
    assert.equal(p.state.loading.value, false)
    assert.equal(p.state.items.value.filter(item => item.conflict).length, 3)
    assert.equal(p.state.checkedItems.value.length, 1)
    p.state.handleSelectAll(false)
    await p.state.handleImport()
    assert.equal(p.events.length, 0, 'empty selection cannot submit')
    p.state.handleSelectAll(true)
    await p.state.handleImport()
    assert.equal(p.calls.length, 0, 'draft scan must not query globals or call any import endpoint/lock')
    const [event, drafts] = p.events[0]
    assert.equal(event, 'select')
    assert.equal(drafts[0].type, type)
    assert.equal(drafts[0].name, 'ok')
    assert.equal(type === 'skill' ? drafts[0].files[0] : drafts[0].file, source[type === 'skill' ? 2 : 1])
    if (type === 'skill') assert.deepEqual(Array.from(drafts[0].relPaths), ['SKILL.md', 'assets/icon.bin'])
  })
  test(`${type}: late scans cannot replace a new directory or update an unmounted dialog`, async () => {
    let resolve
    const delayed = new Promise(done => { resolve = done })
    const oldFiles = files('old')
    oldFiles[0].text = () => delayed
    const p = setup(component, ['items', 'loadItems', 'loading'], { props: { visible: true, draftMode: true, files: oldFiles } })
    p.props.files = files('new')
    await p.state.loadItems()
    resolve('---\nname: old\n---')
    await flush()
    assert.equal(p.state.items.value[0].name, 'new')
    let finish
    p.props.files = [file(type === 'skill' ? 'root/late/SKILL.md' : 'root/late.md', () => new Promise(done => { finish = done }))]
    const pending = p.state.loadItems()
    p.unmount.forEach(handler => handler())
    finish('---\nname: late\n---')
    await pending
    assert.equal(p.state.items.value[0].name, 'new')
  })
  test(`${type}: standalone mode retains global API and group destination`, async () => {
    const p = setup(component, ['handleImport', 'items'], { props: { visible: true, files: files(), groupId: 'group' } })
    await flush()
    await p.state.handleImport()
    assert.deepEqual(p.calls.map(call => call[0]), ['fetchResources', 'importBegin', type === 'skill' ? 'importSkill' : 'importMdConfig', 'importEnd'])
    assert.equal(p.calls[2][1].groupId, 'group')
    assert.ok(p.events.some(([event]) => event === 'success'))
  })
}

test('scanners retain existing boundaries and original File references', async () => {
  const skill = setup('resource/ImportSkillDialog', ['scanFiles'])
  assert.equal((await skill.state.scanFiles([file('single/SKILL.md', '---\nname: direct\n---')])).length, 0)
  assert.equal((await skill.state.scanFiles([file('root/a/deep/SKILL.md', '---\nname: deep\n---')])).length, 0)
  const md = setup('resource/ImportAgentDialog', ['scanFiles'])
  const valid = mdFiles()[0]
  const result = await md.state.scanFiles([valid, file('root/invalid.md', 'no frontmatter'), file('root/deep/nested.md', '---\nname: nested\n---'), file('root/plain.txt', '---\nname: plain\n---')])
  assert.equal(result.length, 1)
  assert.equal(result[0].file, valid)
})

function addSetup(options = {}) {
  return setup('preset/AddResourceDialog', ['handleImportsSelected', 'handleConfirm', 'draftPrivates', 'checkedDraftIds',
    'privateImportNames', 'privateFormType', 'existingResources', 'submitting', 'dialogVisible', 'resetSession'], options)
}
const local = (type, name) => type === 'skill' ? { type, name, description: '', files: skillFiles(name), relPaths: ['SKILL.md', 'assets/icon.bin'] }
  : { type, name, description: '', file: mdFiles(name)[0] }

test('outer draft staging, unchecked resources and cancellation produce zero writes; names respect owner/type and include unchecked drafts', async () => {
  const p = addSetup()
  p.state.existingResources.value = [
    { name: 'global', type: 'skill' }, { name: 'other', type: 'skill', owner_preset_id: 'other' },
    { name: 'different-type', type: 'mdconfig', owner_preset_id: 'target' }, { name: 'private', type: 'skill', owner_preset_id: 'target' },
  ]
  const draft = local('skill', 'draft')
  p.state.handleImportsSelected([draft])
  assert.equal(p.state.draftPrivates.value[0].localImport, draft)
  p.state.privateFormType.value = 'skill'
  assert.deepEqual(Array.from(p.state.privateImportNames.value), ['private', 'draft'])
  p.state.checkedDraftIds.value.clear()
  await p.state.handleConfirm()
  p.state.dialogVisible.value = false
  assert.equal(p.calls.length, 0)
  p.state.resetSession()
  assert.equal(p.state.draftPrivates.value.length, 0)
})

test('outer confirmation uses private APIs, allows global/other owner names, consumes successes and retries only remaining files', async () => {
  let fail = true
  const p = addSetup({
    listPresetResources: async () => [{ name: 'shared', type: 'skill' }, { name: 'shared', type: 'skill', owner_preset_id: 'other' }],
    importPrivateMdConfig: async (_, data) => { if (fail) throw new Error('disk blocked'); return { id: 'md', ...data } },
  })
  const skill = local('skill', 'shared'), md = local('mdconfig', 'second')
  p.state.handleImportsSelected([skill, md])
  await p.state.handleConfirm()
  assert.equal(p.state.draftPrivates.value.length, 1)
  assert.equal(p.state.draftPrivates.value[0].localImport.file, md.file)
  assert.ok(p.messages.some(([, message]) => message.includes('second：disk blocked')))
  fail = false
  await p.state.handleConfirm()
  assert.equal(p.state.draftPrivates.value.length, 0)
  const writes = p.calls.filter(([name]) => name.startsWith('importPrivate'))
  assert.deepEqual(writes.map(([name, preset]) => [name, preset]), [['importPrivateSkill', 'target'], ['importPrivateMdConfig', 'target'], ['importPrivateMdConfig', 'target']])
  assert.equal(writes[0][2].files, skill.files)
  assert.equal(p.calls.filter(([name]) => name === 'importBegin').length, 2)
  assert.equal(p.calls.filter(([name]) => name === 'importEnd').length, 2)
  assert.equal(p.calls.filter(([name]) => ['createPrivateResource', 'importSkill', 'importMdConfig', 'linkResources'].includes(name)).length, 0)
})

test('outer final preflight blocks current owner duplicates before any writes', async () => {
  const p = addSetup({ listPresetResources: async () => [{ name: 'same', type: 'skill', owner_preset_id: 'target' }] })
  p.state.handleImportsSelected([local('skill', 'same')])
  await p.state.handleConfirm()
  assert.deepEqual(p.calls.map(([name]) => name), ['listPresetResources'])
  assert.equal(p.state.draftPrivates.value.length, 1)
})

test('outer submission locks closure and snapshots preset across double submission and preset changes', async () => {
  let resume
  const gate = new Promise(resolve => { resume = resolve })
  const p = addSetup({ importPrivateSkill: async (_, data) => { await gate; return { id: 'skill', ...data } } })
  p.props.visible = true
  p.state.handleImportsSelected([local('skill', 'one'), local('mdconfig', 'two')])
  const pending = p.state.handleConfirm()
  await flush()
  p.state.dialogVisible.value = false
  assert.equal(p.events.length, 0)
  await p.state.handleConfirm()
  p.props.presetID = 'new'
  p.watchers.find(watcher => watcher.options.flush === 'sync').handler()
  assert.equal(p.state.draftPrivates.value.length, 2, 'in-flight selection is not cleared')
  resume()
  await pending
  const writes = p.calls.filter(([name]) => name.startsWith('importPrivate'))
  assert.equal(writes.length, 2)
  assert.ok(writes.every(([, preset]) => preset === 'target'))
  assert.equal(p.events.filter(([name]) => name === 'update:visible').length, 0, 'old completion cannot close a new preset dialog')
  assert.equal(p.state.draftPrivates.value.length, 0)
  assert.equal(p.state.submitting.value, false)
})

test('directory picker reset permits reselection and cancellation preserves state; only supported types have local mode', () => {
  const p = setup('preset/CreatePrivateResourceDialog', ['directoryInput', 'chooseDirectory', 'handleDirectoryChange', 'importFiles', 'importVisible', 'mode', 'canImport'])
  let clicked = 0
  p.state.directoryInput.value = { value: 'previous', click: () => clicked++ }
  p.state.chooseDirectory()
  assert.equal(p.state.directoryInput.value.value, '')
  assert.equal(clicked, 1)
  p.props.visible = true
  p.state.mode.value = 'local'
  p.state.handleDirectoryChange({ target: { files: skillFiles() } })
  const previous = p.state.importFiles.value
  p.state.handleDirectoryChange({ target: { files: [] } })
  assert.equal(p.state.importFiles.value, previous)
  assert.equal(p.calls.filter(([name]) => name.startsWith('import')).length, 0)
  p.props.type = 'config'
  assert.equal(p.state.canImport.value, false)
  assert.match(p.source, /v-if="canImport" label="local"/)
})
