import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

// Run the actual SFC selection code, without mounting UI or adding dependencies.
const file = '../src/components/preset/CreatePrivateResourceDialog.vue'
const source = readFileSync(new URL(file, import.meta.url), 'utf8').match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
const ast = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true)
const wanted = new Set(['visibleSources', 'sourceGroups', 'toggleAll', 'toggleSource', 'togglePresetExpanded'])
const declarations = ast.statements.filter((node) =>
  ts.isFunctionDeclaration(node) ? wanted.has(node.name?.text)
    : ts.isVariableStatement(node) && node.declarationList.declarations.some((d) => wanted.has(d.name.getText(ast))),
)
assert.equal(declarations.length, wanted.size)
const code = ts.transpileModule(declarations.map((node) => node.getText(ast)).join('\n'), {
  compilerOptions: { target: ts.ScriptTarget.ES2022 },
}).outputText
const ref = (value) => ({ value })

for (const type of ['skill', 'mdconfig', 'config', 'prompt']) {
  test(`${type}: preset tree selection respects locks, search and other presets`, () => {
    const resource = (id, owner, name, copyState) => ({ id, type, owner_preset_id: owner, sourcePresetName: owner, name, copyState })
    const a1 = resource('a1', 'a', 'first')
    const a2 = resource('a2', 'a', 'second')
    const copied = resource('copied', 'a', 'copied', 'copied')
    const legacy = resource('legacy', 'a', 'conflict', 'legacy-name')
    const draft = resource('draft', 'a', 'draft')
    const b1 = resource('b1', 'b', 'other')
    const c1 = resource('c1', 'c', 'already', 'copied')
    const context = {
      sources: ref([a1, a2, copied, legacy, draft, b1, c1]),
      search: ref(''), checked: ref(new Set(['b1'])),
      props: { excludedSourceIds: ['draft'] }, expandedPresets: ref([]),
      computed: (getter) => ({ get value() { return getter() } }),
    }
    const { groups, toggle, toggleOne, expand } = runInNewContext(`${code}\n({ groups: sourceGroups, toggle: toggleAll, toggleOne: toggleSource, expand: togglePresetExpanded })`, context)
    const group = (id) => groups.value.find((g) => g.id === id)
    assert.deepEqual(Array.from(groups.value, (g) => g.id), ['a', 'b', 'c'])
    assert.equal(group('a').selectable.length, 2)
    assert.equal(group('a').allChecked, false)
    assert.equal(group('c').selectable.length, 0)
    assert.equal(group('c').allChecked, false)
    expand('a')
    assert.deepEqual(Array.from(context.expandedPresets.value), ['a'])
    expand('a')
    assert.deepEqual(Array.from(context.expandedPresets.value), [], 'expand/collapse does not alter selection')
    toggleOne('a1')
    assert.equal(group('a').indeterminate, true)
    toggle(group('a').resources)
    assert.equal(group('a').allChecked, true)
    assert.equal(group('a').indeterminate, false)
    assert.deepEqual(Array.from(context.checked.value).sort(), ['a1', 'a2', 'b1'])
    toggleOne('copied')
    toggleOne('legacy')
    toggleOne('draft')
    assert.deepEqual(Array.from(context.checked.value).sort(), ['a1', 'a2', 'b1'])
    context.search.value = 'first'
    toggle(group('a').resources)
    assert.deepEqual(Array.from(context.checked.value).sort(), ['a2', 'b1'], 'search cancellation must keep hidden selection and other presets')
    toggle(group('a').resources)
    context.search.value = ''
    toggle(group('a').resources)
    assert.deepEqual(Array.from(context.checked.value), ['b1'])
    toggle(group('c').resources)
    assert.deepEqual(Array.from(context.checked.value), ['b1'], 'a locked-only preset cannot change selection')
  })
}
