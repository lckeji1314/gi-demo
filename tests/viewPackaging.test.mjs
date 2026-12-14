/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { existsSync } from 'node:fs'
import test from 'node:test'

const root = new URL('../', import.meta.url)

test('系统日志页面必须存在于发布源码中', () => {
  assert.ok(existsSync(new URL('src/views/extras/logs/index.vue', root)), '缺少 /extras/logs 对应的视图')
})

test('Git 归档不能因忽略规则遗漏本地 Vue 视图', { skip: !existsSync(new URL('.git', root)) }, () => {
  const ignored = execFileSync('git', ['ls-files', '-z', '--others', '--ignored', '--exclude-standard', '--', 'src/views/'], {
    cwd: root,
    encoding: 'utf8'
  })
  assert.deepEqual(ignored.split('\0').filter((file) => file.endsWith('.vue')), [])
})
