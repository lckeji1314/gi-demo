/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import test from 'node:test'

import { thumbUrl } from './thumb.ts'

test('only appends thumbnails to same-origin uploads URLs', () => {
  assert.equal(thumbUrl('/uploads/photo.png', 128), '/uploads/photo.png?thumb=128')
  assert.equal(thumbUrl('https://other.example.com/uploads/photo.png', 128), 'https://other.example.com/uploads/photo.png')
})

test('processes same-origin absolute uploads URLs', () => {
  const globalWithWindow = globalThis as unknown as { window?: unknown }
  const previousWindow = globalWithWindow.window
  Object.defineProperty(globalWithWindow, 'window', {
    configurable: true,
    value: { location: { origin: 'https://app.example.com' } }
  })
  try {
    assert.equal(
      thumbUrl('https://app.example.com/uploads/photo.png?download=1', 128),
      'https://app.example.com/uploads/photo.png?download=1&thumb=128'
    )
  } finally {
    if (previousWindow === undefined) Reflect.deleteProperty(globalWithWindow, 'window')
    else Object.defineProperty(globalWithWindow, 'window', { configurable: true, value: previousWindow })
  }
})

test('replaces an existing thumb parameter before the URL fragment', () => {
  assert.equal(thumbUrl('/uploads/photo.png?thumb=64&v=2#preview', 256), '/uploads/photo.png?thumb=256&v=2#preview')
})
