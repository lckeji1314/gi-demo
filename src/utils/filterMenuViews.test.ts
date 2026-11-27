/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import test from 'node:test'
import { filterMenuViews } from './filterMenuViews.ts'

const hasView = (view: string) => ['system/user/index', 'recharge/charge/index'].includes(view)

test('removes missing pages and nested directories that become empty', () => {
  const menus = [{
    path: '/retired',
    component: 'Layout',
    children: [{
      path: '/retired/group',
      component: 'ParentView',
      children: [{ path: '/retired/page', component: 'retired/page/index' }]
    }]
  }]

  assert.deepEqual(filterMenuViews(menus, hasView), [])
  assert.equal(menus[0].children[0].children.length, 1)
})

test('retains valid pages and repairs a directory redirect to a removed child', () => {
  const menus = [{
    path: '/system',
    component: 'Layout',
    redirect: '/system/retired',
    children: [
      { path: '/system/retired', component: 'retired/config/index' },
      { path: '/system/user', component: 'system/user/index', title: '用户管理' }
    ]
  }]

  const [result] = filterMenuViews(menus, hasView)
  assert.equal(result.component, 'Layout')
  assert.equal(result.redirect, '/system/user')
  assert.equal(result.children.length, 1)
  assert.equal(result.children[0].title, '用户管理')
  assert.equal(menus[0].children.length, 2)
  assert.equal(menus[0].redirect, '/system/retired')
})

test('preserves external links, existing iframe host pages and standalone redirects', () => {
  const menus = [
    { path: 'https://example.test', component: '' },
    { path: 'mailto:support@example.test', component: 'external' },
    { path: '/external', component: 'https://example.test/embed' },
    { path: '/charge', component: 'recharge/charge/index' },
    { path: '/alias', component: '', redirect: '/home' },
    { path: '/layout', component: 'Layout' }
  ]

  assert.deepEqual(filterMenuViews(menus, hasView).map((menu) => menu.path), menus.map((menu) => menu.path))
})
