/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'

// 执行页面本身的状态和处理函数，保留 Vue 响应式行为，隔离列表及弹窗依赖。
function selectDeclarations(source, entryNames) {
  const ast = ts.createSourceFile('plugin.ts', source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const declarations = new Map()
  for (const statement of ast.statements) {
    if (ts.isVariableStatement(statement)) {
      for (const declaration of statement.declarationList.declarations) {
        if (ts.isIdentifier(declaration.name)) declarations.set(declaration.name.text, statement)
      }
    } else if (ts.isFunctionDeclaration(statement) && statement.name) {
      declarations.set(statement.name.text, statement)
    }
  }
  const selected = new Set()
  function include(name) {
    const statement = declarations.get(name)
    assert.ok(statement, `Missing actual plugin declaration: ${name}`)
    if (selected.has(statement)) return
    selected.add(statement)
    function visit(node) {
      if (ts.isIdentifier(node) && declarations.has(node.text)) include(node.text)
      ts.forEachChild(node, visit)
    }
    ts.forEachChild(statement, visit)
  }
  entryNames.forEach(include)
  return ast.statements.filter((statement) => selected.has(statement)).map((statement) => statement.getText(ast)).join('\n')
}

function loadEditor(update = async () => {}) {
  const source = readFileSync(new URL('../src/views/system/plugin/index.vue', import.meta.url), 'utf8')
  const script = parse(source).descriptor.scriptSetup.content
  const names = ['editForm', 'editFile', 'editCurrentFile', 'editVisible', 'editSaving', 'onEdit', 'selectEditFile', 'resetEditFile', 'submitEdit']
  const code = `${selectDeclarations(script, names)}\nexports.state = { ${names.join(', ')} };`
  const exports = {}
  const requests = []
  const warnings = []
  const successes = []
  let refreshCount = 0
  runInNewContext(ts.transpileModule(code, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText, {
    ...vue,
    exports,
    File,
    FormData,
    Message: { warning: (message) => warnings.push(message), success: (message) => successes.push(message) },
    updatePlugin: async (data) => {
      requests.push(data)
      return update(data)
    },
    refresh: () => { refreshCount++ }
  })
  return { ...exports.state, requests, warnings, successes, refreshCount: () => refreshCount }
}

function pluginRecord(overrides = {}) {
  return {
    id: 17,
    name: '原对接插件',
    description: '原说明',
    updateTime: '2026-10-24 12:00:00',
    originalName: 'original.zip',
    fileName: 'stored-original.zip',
    fileSize: 42,
    ...overrides
  }
}

function loadUpdateApi() {
  const source = readFileSync(new URL('../src/apis/system/plugin.ts', import.meta.url), 'utf8')
  const code = `${selectDeclarations(source, ['updatePlugin'])}\nexports.update = updatePlugin;`
  const exports = {}
  const requests = []
  runInNewContext(ts.transpileModule(code, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText, {
    exports,
    File,
    FormData,
    http: {
      post: (...args) => {
        requests.push(args)
        return Promise.resolve({ success: true })
      }
    }
  })
  return { update: exports.update, requests }
}

test('opening and reopening plugin editing restores metadata and clears a pending replacement', () => {
  const state = loadEditor()
  const original = pluginRecord()
  state.onEdit(original)
  assert.deepEqual({ ...state.editForm }, { id: 17, name: original.name, description: original.description, updateTime: original.updateTime })
  assert.equal(state.editVisible.value, true)
  assert.deepEqual({ ...state.editCurrentFile }, { name: 'original.zip', size: 42 })
  assert.equal(state.editFile.value, undefined)

  const replacement = new File(['replacement'], 'replacement.zip')
  assert.equal(state.selectEditFile(replacement), false)
  assert.equal(state.editFile.value, replacement)
  state.onEdit(pluginRecord({ id: 18, name: '另一个插件', description: null, originalName: 'another.7z', fileSize: 128 }))
  assert.equal(state.editFile.value, undefined)
  assert.equal(state.editForm.id, 18)
  assert.equal(state.editForm.name, '另一个插件')
  assert.equal(state.editForm.description, '')
  assert.deepEqual({ ...state.editCurrentFile }, { name: 'another.7z', size: 128 })
})

test('replacement selection accepts supported archives and never starts an upload', () => {
  const state = loadEditor()
  state.onEdit(pluginRecord())
  for (const name of ['replacement.zip', 'replacement.RAR', 'replacement.7z']) {
    const file = new File(['replacement'], name)
    assert.equal(state.selectEditFile(file), false)
    assert.equal(state.editFile.value, file)
  }
  const limitFile = new File(['content'], 'limit.zip')
  Object.defineProperty(limitFile, 'size', { value: 100 * 1024 * 1024 })
  assert.equal(state.selectEditFile(limitFile), false)
  assert.equal(state.editFile.value, limitFile)
  assert.equal(state.requests.length, 0)
  assert.equal(state.warnings.length, 0)
})

test('invalid replacements leave the previously selected archive available', () => {
  const state = loadEditor()
  const valid = new File(['valid'], 'valid.zip')
  state.selectEditFile(valid)
  const oversized = new File(['content'], 'oversized.zip')
  Object.defineProperty(oversized, 'size', { value: 100 * 1024 * 1024 + 1 })
  for (const invalid of [new File(['text'], 'readme.txt'), new File([], 'empty.zip'), oversized]) {
    assert.equal(state.selectEditFile(invalid), false)
    assert.equal(state.editFile.value, valid)
  }
  assert.equal(state.warnings.length, 3)
  assert.equal(state.requests.length, 0)
  state.resetEditFile()
  assert.equal(state.editFile.value, undefined)
  assert.deepEqual({ ...state.editCurrentFile }, { name: '', size: 0 })
})

test('saving metadata alone sends edited fields and refreshes the list', async () => {
  const state = loadEditor()
  state.onEdit(pluginRecord())
  Object.assign(state.editForm, { name: '更新后的插件', description: '更新说明', updateTime: '2026-10-25 18:30:00' })
  const closed = []
  await state.submitEdit((value) => closed.push(value))
  assert.equal(state.requests.length, 1)
  assert.deepEqual({ ...state.requests[0] }, { id: 17, name: '更新后的插件', description: '更新说明', updateTime: '2026-10-25 18:30:00', file: undefined })
  assert.deepEqual(closed, [true])
  assert.equal(state.refreshCount(), 1)
  assert.equal(state.successes.length, 1)
  assert.equal(state.editSaving.value, false)
})

test('failed replacement saves retain edited metadata and the file for a retry', async () => {
  let rejectSave
  let attempts = 0
  const state = loadEditor(() => {
    attempts++
    if (attempts !== 1) return Promise.resolve()
    return new Promise((resolve, reject) => {
      rejectSave = reject
    })
  })
  state.onEdit(pluginRecord())
  state.editForm.name = '待保存名称'
  state.editForm.description = '待保存说明'
  state.editForm.updateTime = '2026-10-25 19:00:00'
  const replacement = new File(['updated archive'], 'updated.7z')
  state.selectEditFile(replacement)
  const closed = []
  const saving = state.submitEdit((value) => closed.push(value))
  assert.equal(state.editSaving.value, true)
  assert.equal(state.requests[0].file, replacement)
  rejectSave(new Error('network unavailable'))
  await saving
  assert.deepEqual(closed, [false])
  assert.equal(state.refreshCount(), 0)
  assert.equal(state.successes.length, 0)
  assert.equal(state.editSaving.value, false)
  assert.equal(state.editVisible.value, true)
  assert.equal(state.editFile.value, replacement)
  assert.deepEqual({ ...state.editForm }, { id: 17, name: '待保存名称', description: '待保存说明', updateTime: '2026-10-25 19:00:00' })
  await state.submitEdit((value) => closed.push(value))
  assert.deepEqual(closed, [false, true])
  assert.equal(state.requests.length, 2)
  assert.equal(state.requests[1].file, replacement)
  assert.equal(state.requests[1].name, '待保存名称')
  assert.equal(state.refreshCount(), 1)
  assert.equal(state.editSaving.value, false)
})

test('canceling a selected replacement retains the existing archive and saves metadata only', async () => {
  const state = loadEditor()
  state.onEdit(pluginRecord())
  state.selectEditFile(new File(['replacement'], 'replacement.zip'))
  // 与页面“取消替换”按钮的绑定相同，仅清除待上传文件。
  state.editFile.value = undefined
  state.editForm.description = '只更新说明'
  const closed = []
  await state.submitEdit((value) => closed.push(value))
  assert.deepEqual({ ...state.editCurrentFile }, { name: 'original.zip', size: 42 })
  assert.equal(state.requests[0].file, undefined)
  assert.equal(state.requests[0].description, '只更新说明')
  assert.deepEqual(closed, [true])
})

test('saving requires both a plugin name and update time before making a request', async () => {
  const state = loadEditor()
  state.onEdit(pluginRecord())
  const closed = []
  state.editForm.name = ''
  await state.submitEdit((value) => closed.push(value))
  state.editForm.name = '插件名称'
  state.editForm.updateTime = ''
  await state.submitEdit((value) => closed.push(value))
  assert.deepEqual(closed, [false, false])
  assert.equal(state.requests.length, 0)
  assert.equal(state.refreshCount(), 0)
  assert.equal(state.warnings.length, 2)
  assert.equal(state.editSaving.value, false)
})

test('the update API preserves JSON requests when no replacement file is selected', async () => {
  const api = loadUpdateApi()
  const data = { id: 17, name: '插件名称', description: '说明', updateTime: '2026-10-25 18:30:00' }
  await api.update(data)
  assert.equal(api.requests.length, 1)
  assert.equal(api.requests[0][0], '/system/plugin/update')
  assert.equal(api.requests[0][1], data)
  assert.equal(api.requests[0][1] instanceof FormData, false)
})

test('the update API sends metadata and replacement archive together as multipart data', async () => {
  const api = loadUpdateApi()
  const file = new File(['updated archive'], 'updated.zip', { type: 'application/zip' })
  const data = { id: 17, name: '插件名称', description: '说明', updateTime: '2026-10-25 18:30:00', file }
  await api.update(data)
  assert.equal(api.requests.length, 1)
  const [url, body, config] = api.requests[0]
  assert.equal(url, '/system/plugin/update')
  assert.ok(body instanceof FormData)
  assert.deepEqual([...body.keys()].sort(), ['description', 'file', 'id', 'name', 'updateTime'])
  assert.equal(body.get('id'), '17')
  assert.equal(body.get('name'), data.name)
  assert.equal(body.get('description'), data.description)
  assert.equal(body.get('updateTime'), data.updateTime)
  assert.equal(body.get('file').name, 'updated.zip')
  assert.equal(await body.get('file').text(), 'updated archive')
  assert.equal(config.timeout, 5 * 60 * 1000)
  assert.equal(Object.keys(config.headers || {}).some((header) => header.toLowerCase() === 'content-type'), false)
})
