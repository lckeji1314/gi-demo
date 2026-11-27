import type { Component } from 'vue'

/**
 * 运行时按名称解析 Arco 图标组件（支持 'icon-user' / 'IconUser' 两种写法）。
 * 图标库整体作为一个异步 chunk 首次调用时才加载（菜单图标来自数据库，
 * 无法在编译期枚举，只能整库懒加载；不阻塞首屏/登录页）。
 */
let iconModule: Record<string, Component> | null = null
let loading: Promise<Record<string, Component>> | null = null

const loadIconModule = () => {
  if (!loading) {
    loading = import('@arco-design/web-vue/es/icon').then((mod) => {
      iconModule = mod as unknown as Record<string, Component>
      return iconModule
    })
  }
  return loading
}

/** 'icon-user' -> 'IconUser'；已是 PascalCase 的原样返回 */
export const toArcoIconName = (name = ''): string => {
  if (!name) return ''
  if (name.startsWith('Icon')) return name
  if (name.startsWith('icon-')) {
    const pascal = name
      .split('-')
      .slice(1)
      .map((p) => p.charAt(0).toUpperCase() + p.slice(1))
      .join('')
    return `Icon${pascal}`
  }
  return ''
}

/** 异步解析图标组件；未加载完成或名称无效时返回 null */
export const resolveArcoIcon = async (name: string): Promise<Component | null> => {
  const compName = toArcoIconName(name)
  if (!compName) return null
  const mod = iconModule ?? await loadIconModule()
  return mod[compName] ?? null
}
