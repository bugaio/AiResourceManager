import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

// Exercise the real SFC handlers without mounting unrelated UI or adding a test framework.
function handlerSource(file, names) {
  const source = readFileSync(new URL(file, import.meta.url), 'utf8')
    .match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  const ast = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true)
  return names.map((name) => {
    const declaration = ast.statements.find((node) =>
      ts.isFunctionDeclaration(node) && node.name?.text === name)
    assert.ok(declaration, `${file}: ${name} must exist`)
    return ts.transpileModule(declaration.getText(ast), {
      compilerOptions: { target: ts.ScriptTarget.ES2022 },
    }).outputText
  }).join('\n')
}

const batchSource = handlerSource('../src/components/resource/ResourcePanel.vue', ['handleBatchDeploy'])
const confirmSource = handlerSource('../src/components/deploy/DeployDialog.vue', ['handleConfirm', 'doMergeDeploy'])
const ref = (value) => ({ value })

function panel(type, selected, current, load) {
  const errors = []
  const context = {
    props: { type },
    state: ref({ resources: current, currentGroupId: '0' }),
    selectionStore: { selectedIdsForType: (requestedType) => {
      assert.equal(requestedType, type)
      return new Set(selected)
    } },
    getResource: load,
    deployResources: ref([]),
    deployGroupId: ref(undefined),
    deployDialogVisible: ref(false),
    ElMessage: { error: (message) => errors.push(message) },
  }
  return { context, errors, deploy: runInNewContext(`${batchSource}\nhandleBatchDeploy`, context) }
}

for (const type of ['skill', 'mdconfig', 'config', 'prompt']) {
  for (const scenario of ['pagination', 'search', 'empty filtered page']) {
    test(`${type}: ${scenario} keeps every selected resource through deployment`, async () => {
      const resources = ['a', 'b', 'c'].map((id) => ({ id: `${type}-${id}`, type, name: id }))
      const ids = resources.map((resource) => resource.id)
      const current = scenario === 'empty filtered page' ? [] : resources.slice(-1)
      const requested = []
      const { context, deploy, errors } = panel(type, ids, current, async (id) => {
        requested.push(id)
        // Reverse completion order: deployment must still follow selection order.
        await new Promise((resolve) => setTimeout(resolve, ids.length - ids.indexOf(id)))
        return resources.find((resource) => resource.id === id)
      })
      const pending = deploy()
      assert.equal(context.deployDialogVisible.value, false, 'wait for complete resource details')
      await pending
      assert.deepEqual(requested, ids)
      assert.deepEqual(Array.from(context.deployResources.value, (resource) => resource.id), ids)
      assert.equal(context.deployDialogVisible.value, true)
      assert.deepEqual(errors, [])

      // Run the actual dialog confirmation and merge handler to inspect final API requests.
      const deployed = []
      const preflight = []
      const confirm = runInNewContext(`${confirmSource}\nhandleConfirm`, {
        props: { resources: context.deployResources.value, groupId: context.deployGroupId.value },
        selectedTargets: ref([{ path: '/regression-target' }]),
        needsConflictCheck: ref(type === 'config' || type === 'prompt'),
        track: ref(false),
        checkConflicts: async (request) => { preflight.push(request); return { has_conflict: false } },
        deployStore: { deploy: async (request) => deployed.push(request) },
        saveAlias: async () => {},
        handleClose: () => {},
        ElMessage: { success: () => {}, error: assert.fail },
      })
      await confirm()
      assert.equal(deployed.length, 1)
      assert.deepEqual(Array.from(deployed[0].resource_ids), ids)
      for (const request of preflight) assert.deepEqual(Array.from(request.resource_ids), ids)
    })
  }

  test(`${type}: a failed detail request blocks partial deployment`, async () => {
    const { context, deploy, errors } = panel(type, ['a', 'b'], [{ id: 'b' }], async (id) => {
      if (id === 'a') throw new Error('resource unavailable')
      return { id, type }
    })
    await deploy()
    assert.equal(context.deployDialogVisible.value, false)
    assert.equal(context.deployResources.value.length, 0)
    assert.deepEqual(errors, ['resource unavailable'])
  })
}

test('empty selection does not request details or open deployment', async () => {
  const { context, deploy } = panel('skill', [], [], () => assert.fail('unexpected request'))
  await deploy()
  assert.equal(context.deployDialogVisible.value, false)
})
