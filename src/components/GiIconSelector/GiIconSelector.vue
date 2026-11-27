<template>
  <a-popover trigger="click">
    <a-input placeholder="请选择图标" :model-value="modelValue" :allow-clear="false" readonly>
      <template #prefix>
        <template v-if="modelValue">
          <component :is="(ArcoIcons as Record<string, any>)[modelValue]" v-if="props.type === 'arco' && (ArcoIcons as Record<string, any>)[modelValue]" :size="16" />
          <Icon v-else-if="props.type === 'iconify'" :icon="currentIconifyIcon" :size="16" />
          <GiSvgIcon v-else-if="props.type === 'custom'" :size="16" :name="modelValue" />
        </template>
        <icon-search v-else />
      </template>
    </a-input>

    <template #content>
      <div class="container" :class="{ 'is-list': !isGridView }">
        <!-- 图标类型选择 -->
        <a-row v-if="showTypeSelector" style="margin-bottom: 8px">
          <a-select v-model="currentType" placeholder="选择图标类型" size="small" style="width: 100%" @change="onTypeChange">
            <a-option value="arco">Arco Design 图标</a-option>
            <a-option value="iconify">Iconify 图标库</a-option>
            <a-option value="custom">自定义 SVG 图标</a-option>
          </a-select>
        </a-row>

        <!-- Iconify 图标库选择 -->
        <a-row v-if="currentType === 'iconify'" style="margin-bottom: 8px">
          <a-select v-model="currentCollection" placeholder="选择图标库" size="small" style="width: 100%"
            @change="onCollectionChange">
            <a-option v-for="item in ICON_COLLECTIONS" :key="item.value" :value="item.value">
              {{ item.label }} ({{ item.iconCount }})
            </a-option>
          </a-select>
        </a-row>

        <a-row>
          <section style="flex: 1; margin-right: 8px">
            <a-input v-model="searchValue" placeholder="搜索图标名称" allow-clear size="small" @input="search"
              @clear="search">
              <template #prefix>
                <icon-search />
              </template>
            </a-input>
          </section>

          <a-button size="small" @click="isGridView = !isGridView">
            <template #icon>
              <icon-apps v-if="isGridView" />
              <icon-unordered-list v-else />
            </template>
          </a-button>
        </a-row>

        <section class="icon-list">
          <a-row wrap :gutter="4">
            <a-col v-for="item of currentPageIconList" :key="item" :span="isGridView ? 3 : 8">
              <div class="icon-item" :class="{ active: modelValue === item }" @click="handleSelectedIcon(item)">
                <component :is="(ArcoIcons as Record<string, any>)[item]" v-if="currentType === 'arco'" :size="20" />
                <Icon v-else-if="currentType === 'iconify'" :icon="item" :size="20" />
                <GiSvgIcon v-else :name="item" :size="20"></GiSvgIcon>
                <div class="gi_line_1 icon-name">{{ getDisplayName(item) }}</div>
              </div>
            </a-col>
          </a-row>
        </section>

        <a-row justify="center" align="center">
          <a-pagination size="mini" :page-size="pageSize" :total="total" :show-size-changer="false"
            @change="onPageChange"></a-pagination>
        </a-row>
      </div>
    </template>
  </a-popover>
</template>

<script setup lang="ts">
import type { IconSelectorProps as Props } from './type'
import { Icon, addCollection, listIcons } from '@iconify/vue'
type IconifyJSON = Parameters<typeof addCollection>[0]
import { Message } from '@arco-design/web-vue'
import * as ArcoIcons from '@arco-design/web-vue/es/icon'
import { useClipboard } from '@vueuse/core'
import { ICON_COLLECTIONS } from './type'

// 动态导入图标集，按需加载避免打包体积过大
const iconCollectionImports: Record<string, () => Promise<{ default: IconifyJSON }>> = {
  'icon-park-outline': () => import('@iconify-json/icon-park-outline/icons.json'),
  'icon-park-solid': () => import('@iconify-json/icon-park-solid/icons.json'),
  'heroicons-outline': () => import('@iconify-json/heroicons-outline/icons.json'),
  'lucide': () => import('@iconify-json/lucide/icons.json'),
  'tabler': () => import('@iconify-json/tabler/icons.json'),
  'material-symbols': () => import('@iconify-json/material-symbols/icons.json'),
  'mdi': () => import('@iconify-json/mdi/icons.json'),
  'ant-design': () => import('@iconify-json/ant-design/icons.json'),
  'ion': () => import('@iconify-json/ion/icons.json'),
  'ph': () => import('@iconify-json/ph/icons.json'),
  'bi': () => import('@iconify-json/bi/icons.json'),
  'fa-solid': () => import('@iconify-json/fa-solid/icons.json'),
  'fa-regular': () => import('@iconify-json/fa-regular/icons.json'),
  'fa-brands': () => import('@iconify-json/fa-brands/icons.json'),
  'ri': () => import('@iconify-json/ri/icons.json'),
}

// 已加载的图标集缓存
const loadedCollections = new Set<string>()

// 按需加载指定图标集
const loadCollection = async (name: string) => {
  if (loadedCollections.has(name)) return
  const importFn = iconCollectionImports[name]
  if (!importFn) return
  const mod = await importFn()
  addCollection(mod.default as unknown as IconifyJSON)
  loadedCollections.add(name)
}

defineOptions({ name: 'GiIconSelector' })

const props = withDefaults(defineProps<Props>(), {
  type: 'arco',
  modelValue: '',
  enableCopy: false,
  iconCollection: 'icon-park-outline'
})

const emit = defineEmits<{
  (e: 'select', payload: { type: 'arco' | 'iconify' | 'custom', value: string }): void
  (e: 'update:modelValue', v: string): void
}>()

// 自定义图标模块
const SvgIconModules = import.meta.glob('@/icons/*.svg')

// 基础响应式变量
const searchValue = ref('')
const isGridView = ref(true)
const pageSize = 72
const current = ref(1)
const total = ref(0)
const currentPageIconList = ref<string[]>([])
const searchList = ref<string[]>([])

// 图标类型相关
const currentType = ref(props.type)
const showTypeSelector = ref(true)

// Iconify 相关
const currentCollection = ref(props.iconCollection || 'icon-park-outline')

// 图标列表
const IconList = ref<string[]>([])

// 加载指定 Iconify 图标库的图标列表
const loadIconifyIcons = async (collection: string) => {
  await loadCollection(collection)
  return listIcons('', collection)
}

// 初始化图标列表
const initIconList = async () => {
  IconList.value = []
  if (currentType.value === 'arco') {
    IconList.value = Object.keys(ArcoIcons).filter((i) => i !== 'default')
  } else if (currentType.value === 'iconify') {
    IconList.value = await loadIconifyIcons(currentCollection.value)
  } else if (currentType.value === 'custom') {
    for (const path in SvgIconModules) {
      const name = path.replace('/src/icons/', '').replace('.svg', '')
      IconList.value.push(name)
    }
  }
}

// 监听 IconList 变化
watch(IconList, () => {
  total.value = IconList.value.length
  current.value = 1
  currentPageIconList.value = IconList.value.slice(0, pageSize)
})

// 监听类型变化
watch(currentType, () => {
  initIconList()
  searchValue.value = ''
})

// 监听图标库变化
watch(currentCollection, async () => {
  if (currentType.value === 'iconify') {
    IconList.value = await loadIconifyIcons(currentCollection.value)
  }
  searchValue.value = ''
})

// 页面改变
const onPageChange = (page: number) => {
  current.value = page
  if (!searchList.value.length) {
    currentPageIconList.value = IconList.value.slice((page - 1) * pageSize, page * pageSize)
  } else {
    currentPageIconList.value = searchList.value.slice((page - 1) * pageSize, page * pageSize)
  }
}

// 搜索
const search = () => {
  if (searchValue.value) {
    const temp = searchValue.value.toLowerCase()
    if (currentType.value === 'arco') {
      searchList.value = IconList.value.filter((item) => {
        return item.toLowerCase().startsWith((temp.startsWith('icon') ? '' : 'icon') + temp)
      })
    } else if (currentType.value === 'iconify') {
      searchList.value = IconList.value.filter((item) => {
        const iconName = item.split(':')[1] || item
        return iconName.toLowerCase().includes(temp)
      })
    } else {
      searchList.value = IconList.value.filter((item) => {
        return item.toLowerCase().includes(temp)
      })
    }
    total.value = searchList.value.length
    currentPageIconList.value = searchList.value.slice(0, pageSize)
  } else {
    searchList.value = []
    total.value = IconList.value.length
    currentPageIconList.value = IconList.value.slice((current.value - 1) * pageSize, current.value * pageSize)
  }
}

// 获取显示名称
const getDisplayName = (icon: string) => {
  if (currentType.value === 'iconify') {
    return icon.split(':')[1] || icon
  }
  return icon
}

// 获取当前 Iconify 图标（用于预览区展示）
const currentIconifyIcon = computed(() => {
  if (props.type === 'iconify' && props.modelValue) {
    return props.modelValue
  }
  return ''
})

// 选择图标
const handleSelectedIcon = async (icon: string) => {
  emit('select', { type: currentType.value as 'arco' | 'iconify' | 'custom', value: icon })
  emit('update:modelValue', icon)
  if (props.enableCopy) {
    const { isSupported, copied, copy } = useClipboard()
    if (isSupported) {
      await copy(`<Icon icon="${icon}" />`)
      if (copied) {
        Message.success(`已选择并且复制成功 ${getDisplayName(icon)} 图标`)
      }
    }
  }
}

// 切换图标类型
const onTypeChange = () => {
  emit('update:modelValue', '')
}

// 切换图标库
const onCollectionChange = () => {
  emit('update:modelValue', '')
}

// 初始化加载
onMounted(() => {
  initIconList()
})
</script>

<style lang="scss" scoped>
.container {
  width: 420px;
  overflow: hidden;

  .icon-list {
    margin-top: 10px;
    margin-bottom: 10px;

    .icon-item {
      display: flex;
      flex-direction: column;
      align-items: center;
      justify-content: center;
      height: 30px;
      margin-bottom: 4px;
      overflow: hidden;
      cursor: pointer;
      border: 1px dashed var(--color-bg-1);

      .icon-name {
        display: none;
      }

      &.active {
        background-color: rgb(var(--primary-6), 0.05);
        border: 1px dashed rgb(var(--primary-3));
      }

      &:not(.active) {
        &:hover {
          border-color: var(--color-border-3);
        }
      }
    }
  }
}

.is-list {
  min-width: 400px;

  .icon-list {
    height: 300px;
    overflow: hidden;
    overflow-y: auto;

    .icon-item {
      box-sizing: border-box;
      display: flex;
      flex-direction: row;
      align-items: center;
      justify-content: flex-start;
      padding-left: 4px;

      .icon-name {
        display: block;
        margin-left: 6px;
        font-size: 12px;
        color: var(--color-text-2);
      }
    }
  }
}
</style>
