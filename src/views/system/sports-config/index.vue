<template>
  <div class="sports-config-container">
    <a-card title="运动项目全局配置" :bordered="false" class="general-card">
      <a-tabs v-model:active-key="activeTab" v-mobile-tabs class="gi-mobile-tabs" type="rounded" size="large">
        <a-tab-pane v-for="app in appList" :key="app.code" :title="app.name">
          <XingtuConfig v-if="app.code === 'xingtu'" />
          <PojieConfig v-if="app.code === 'pojie'" />
          <JuziConfig v-if="app.code === 'juzi'" />
          <a-form
            v-if="app.type === 'standard'"
            :model="formData[app.code]"
            class="responsive-form"
            layout="vertical"
          >
            <!-- 杀手运动专用字段 -->
            <template v-if="app.code === 'killer_sports'">
              <a-form-item label="公告内容 (选填)" field="announcement">
                <a-textarea
                  v-model="formData[app.code].announcement"
                  placeholder="请输入页面顶部的公告内容，留空则不显示"
                  :auto-size="{ minRows: 3, maxRows: 5 }"
                  allow-clear
                />
              </a-form-item>

              <a-form-item label="杀手基础价格 (元)" field="basePrice">
                <a-input-number
                  v-model="formData[app.code].basePrice"
                  placeholder="请输入杀手基础价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                />
              </a-form-item>

              <a-form-item label="价格倍数" field="priceMultiplier">
                <a-input-number
                  v-model="formData[app.code].priceMultiplier"
                  placeholder="请输入价格倍数"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                />
              </a-form-item>

              <a-form-item label="本站最高等级" field="highestLevel" required>
                <a-input-number
                  v-model="formData[app.code].highestLevel"
                  placeholder="请输入本站最高等级，如 0.1500"
                  :min="0.0001"
                  :step="0.0001"
                  :precision="4"
                  class="full-width-input"
                />
              </a-form-item>

              <a-alert type="info" style="margin-bottom: 16px">学校的四类基础价格由上游学校配置接口动态返回。</a-alert>
            </template>

            <!-- 闪电项目：三项独立配置 -->
            <template v-else-if="app.code === 'shandian'">
              <div class="lightning-project-list">
                <div
                  v-for="item in formData[app.code].lightningList"
                  :key="item.id"
                  class="lightning-project-item"
                >
                  <div class="lightning-project-item__title">{{ item.name }}</div>
                  <a-form :model="item" layout="vertical">
                    <a-form-item label="基础价格 (元)">
                      <a-input-number
                        v-model="item.basePrice"
                        placeholder="请输入基础价格"
                        :min="0"
                        :precision="2"
                        class="full-width-input"
                      />
                    </a-form-item>

                    <a-form-item label="公告内容 (选填)">
                      <a-textarea
                        v-model="item.announcement"
                        placeholder="请输入该项目公告内容，留空则不显示"
                        :auto-size="{ minRows: 3, maxRows: 5 }"
                        allow-clear
                      />
                    </a-form-item>
                  </a-form>
                </div>
              </div>
            </template>

            <a-form-item>
              <a-button type="primary" size="large" :loading="saving" class="full-width-btn" @click="handleSave(app.code)">
                <template #icon><IconSave /></template>
                保存 [{{ app.name }}] 配置
              </a-button>
            </a-form-item>
          </a-form>

          <div v-else-if="app.type === 'dynamic'" class="dynamic-group-container">
            <div class="dynamic-header">
              <span class="dynamic-tip">支持动态新增、删除{{ app.groupName || '' }}相关运动项目，数据将以列表形式存储。</span>
            </div>

            <div
              v-for="(item, index) in formData[app.code].dynamicList"
              :key="item.id"
              class="dynamic-card-item"
            >
              <div class="card-title-bar">
                <span class="item-index">#{{ index + 1 }} {{ item.name || '未命名项目' }}</span>
                <a-button v-if="app.code !== 'leidian'" type="text" status="danger" @click="removeDynamicApp(app.code, index)">
                  <template #icon><IconDelete /></template> 移除
                </a-button>
              </div>

              <a-form :model="item" layout="vertical">
                <!-- 雷电专用简化字段：价格、公告、URL -->
                <template v-if="app.code === 'leidian'">
                  <a-grid :cols="{ xs: 1, sm: 2, md: 2, lg: 3 }" :col-gap="16" :row-gap="0">
                    <a-grid-item>
                      <a-form-item label="项目名称 (必填)">
                        <a-input v-model="item.name" placeholder="如: 雷电步道乐跑" />
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="价格 (元) (必填)">
                        <a-input-number v-model="item.price" placeholder="请输入价格" :min="0" :precision="2" />
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item :span="{ xs: 1, sm: 2, md: 2, lg: 3 }">
                      <a-form-item label="公告内容 (选填)">
                        <a-textarea v-model="item.announcement" placeholder="请输入公告内容" :auto-size="{ minRows: 1, maxRows: 3 }" allow-clear />
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item :span="{ xs: 1, sm: 2, md: 2, lg: 3 }">
                      <a-form-item label="功能跳转按钮 (URL配置)">
                        <div class="url-list-container">
                          <div
                            v-for="(urlItem, urlIndex) in item.urls"
                            :key="urlIndex"
                            class="url-item"
                          >
                            <div class="url-flex-box">
                              <a-input v-model="urlItem.name" placeholder="按钮名称" allow-clear class="flex-item-name" />
                              <a-input v-model="urlItem.url" placeholder="跳转链接" allow-clear class="flex-item-url" />
                              <a-button type="outline" status="danger" class="flex-item-btn" @click="removeLeidianUrl(item, urlIndex)">
                                <template #icon><IconDelete /></template>
                              </a-button>
                            </div>
                          </div>
                          <a-button type="dashed" long class="add-url-btn" @click="addLeidianUrl(item)">
                            <template #icon><IconPlus /></template>
                            添加跳转按钮
                          </a-button>
                        </div>
                      </a-form-item>
                    </a-grid-item>
                  </a-grid>
                </template>

                <!-- 鲸鱼专用完整字段 -->
                <template v-else-if="app.code === 'whale_group'">
                  <a-grid :cols="{ xs: 1, sm: 2, md: 2, lg: 3 }" :col-gap="16" :row-gap="0">
                    <a-grid-item>
                      <a-form-item label="项目名称 (必填)">
                        <a-input v-model="item.name" placeholder="如: 步道乐跑" />
</a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="项目代码 (必填)">
                        <a-input v-model="item.dockingId" placeholder="如: bdlp / keep / ymty / yyd" />
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="源项目ID (必填)">
                        <a-input v-model="item.sourceId" placeholder="请输入源项目ID" />
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="单价 (元) (必填)">
                        <a-input-number v-model="item.price" placeholder="请输入单价" :min="0" :precision="2" />
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="计费方式">
                        <a-radio-group v-model="item.calcType" type="button">
                          <a-radio value="TS">按次</a-radio>
                          <a-radio value="KM">按公里</a-radio>
                        </a-radio-group>
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="启用状态">
                        <a-switch v-model="item.enabled">
                          <template #checked>启用</template>
                          <template #unchecked>禁用</template>
                        </a-switch>
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="对接设置">
                        <a-space wrap :size="12">
                          <a-switch v-model="item.enabledSource">
                            <template #checked>源台</template>
                            <template #unchecked>二开</template>
                          </a-switch>
                          <a-switch v-model="item.needPassword">
                            <template #checked>需密码</template>
                            <template #unchecked>免密码</template>
                          </a-switch>
                        </a-space>
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item :span="{ xs: 1, sm: 2, md: 2, lg: 3 }">
                      <a-form-item label="公告内容 (选填)">
                        <a-textarea v-model="item.announcement" placeholder="请输入公告内容" :auto-size="{ minRows: 1, maxRows: 3 }" allow-clear />
                      </a-form-item>
                    </a-grid-item>
                  </a-grid>
                </template>

                <!-- 通用默认字段 -->
                <template v-else>
                  <a-grid :cols="{ xs: 1, sm: 2, md: 2, lg: 3 }" :col-gap="16" :row-gap="0">
                    <a-grid-item>
                      <a-form-item label="项目名称 (必填)">
                        <a-input v-model="item.name" placeholder="如: 雷电步道乐跑" />
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="价格 (元) (必填)">
                        <a-input-number v-model="item.price" placeholder="请输入价格" :min="0" :precision="2" />
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="对接 ID (必填)">
                        <a-input v-model="item.dockingId" placeholder="请输入后端对接ID" />
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item>
                      <a-form-item label="权限设置">
                        <a-space size="large" wrap>
                          <a-switch v-model="item.enabled">
                            <template #checked>启用</template>
                            <template #unchecked>禁用</template>
                          </a-switch>
                          <a-switch v-model="item.enabledSource">
                            <template #checked>对接源台</template>
                            <template #unchecked>对接二开</template>
                          </a-switch>
                          <a-switch v-model="item.needPassword">
                            <template #checked>需密码</template>
                            <template #unchecked>免密码</template>
                          </a-switch>
                          <a-switch v-model="item.supportQuery">
                            <template #checked>支持查询</template>
                            <template #unchecked>关闭查询</template>
                          </a-switch>
                        </a-space>
                      </a-form-item>
                    </a-grid-item>

                    <a-grid-item :span="{ xs: 1, sm: 2, md: 2, lg: 2 }">
                      <a-form-item label="公告内容 (选填)">
                        <a-textarea v-model="item.announcement" placeholder="请输入公告内容" :auto-size="{ minRows: 1, maxRows: 3 }" allow-clear />
                      </a-form-item>
                    </a-grid-item>
                  </a-grid>
                </template>
              </a-form>
            </div>

            <a-button v-if="app.code !== 'leidian'" type="dashed" long class="add-dynamic-btn" @click="addDynamicApp(app.code)">
              <template #icon><IconPlus /></template>
              新增{{ app.groupName || '' }}运动项目
            </a-button>

            <div class="save-action-bar">
              <a-button type="primary" size="large" :loading="saving" class="full-width-btn" @click="handleSave(app.code)">
                <template #icon><IconSave /></template>
                保存所有{{ app.groupName || '' }}系列配置
              </a-button>
            </div>
          </div>
        </a-tab-pane>
      </a-tabs>
    </a-card>
  </div>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconDelete, IconPlus, IconSave } from '@arco-design/web-vue/es/icon'
import { onMounted, reactive, ref } from 'vue'
import http from '@/utils/http'
import JuziConfig from './components/juzi-config.vue'
import PojieConfig from './components/pojie-config.vue'
import XingtuConfig from './components/xingtu-config.vue'

defineOptions({ name: 'SystemSportsConfig' })

// 定义平台列表
const appList = [
  { code: 'xingtu', name: '星途运动', type: 'xingtu' },
  { code: 'pojie', name: '破界运动', type: 'pojie' },
  { code: 'juzi', name: '橘子运动', type: 'juzi' },
  { code: 'whale_group', name: '鲸鱼系列管理', type: 'dynamic', groupName: '鲸鱼' },
  { code: 'leidian', name: '雷电运动', type: 'dynamic', groupName: '雷电' },
  { code: 'shandian', name: '闪电项目', type: 'standard' },
  { code: 'killer_sports', name: '杀手运动配置', type: 'standard' }
]

const activeTab = ref('whale_group')
const saving = ref(false)

interface UrlItem {
  name: string
  url: string
}

interface LightningProjectConfig {
  id: string
  name: string
  basePrice: number | undefined
  announcement: string
}

interface DynamicAppItem {
  id: string // 唯一标识
  name: string
  price: number | undefined
  dockingId: string
  sourceId?: string // 源项目ID（鲸鱼专用）
  calcType: 'TS' | 'KM'
  needPassword: boolean
  supportQuery?: boolean // 通用字段
  enabled: boolean // 是否启用
  enabledSource: boolean // 是否对接源台
  announcement: string
  urls?: UrlItem[]
}

interface AppConfig {
  basePrice?: number | undefined
  announcement?: string
  lightningList?: LightningProjectConfig[]
  dynamicList?: DynamicAppItem[] // 用于存放动态列表
  whaleList?: DynamicAppItem[] // 鲸鱼系列列表
  leidianList?: any[] // 雷电专用
  // 杀手运动专用字段
  priceMultiplier?: number
  highestLevel?: number
}

const formData = reactive<Record<string, AppConfig>>({})

const lightningProjectItems = [
  { id: 'shandian_xdxy', name: '闪动校园' },
  { id: 'shandian_ydsj', name: '运动世界' },
  { id: 'shandian_xbd', name: '小步点' }
]

const toNumberOrUndefined = (value: unknown) => {
  if (value === undefined || value === null || value === '') {
    return undefined
  }
  const num = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(num) ? num : undefined
}

const createLightningProjects = (): LightningProjectConfig[] => lightningProjectItems.map((item) => ({
  id: item.id,
  name: item.name,
  basePrice: undefined,
  announcement: ''
}))

const normalizeLightningProjects = (
  projects?: Array<Partial<LightningProjectConfig>>
) => {
  return lightningProjectItems.map((item) => {
    const source = projects?.find((project) => project.id === item.id || project.name === item.name)

    return {
      id: source?.id || item.id,
      name: source?.name || item.name,
      basePrice: toNumberOrUndefined(source?.basePrice),
      announcement: source?.announcement?.toString() || ''
    }
  })
}

// 生成唯一ID的方法
const generateId = () => Date.now().toString(36) + Math.random().toString(36).substring(2, 6)

// 初始化数据结构
appList.forEach((app) => {
  if (app.type === 'standard') {
    const baseConfig: AppConfig = {}
    if (app.code === 'shandian') {
      baseConfig.lightningList = createLightningProjects()
    }
    // 杀手运动专用字段
    if (app.code === 'killer_sports') {
      baseConfig.basePrice = undefined
      baseConfig.announcement = ''
      baseConfig.priceMultiplier = undefined
      baseConfig.highestLevel = 0.15
    }
    formData[app.code] = baseConfig
  } else if (app.type === 'dynamic') {
    if (app.code === 'leidian') {
      // 雷电：默认六个子项目（v7 新增无感抓拍、微信小程序）
      formData[app.code] = {
        dynamicList: [
          { id: 'leidian_bdlp', name: '雷电步道乐跑', price: undefined, dockingId: '', sourceId: '', calcType: 'TS', needPassword: true, enabled: true, enabledSource: true, announcement: '', urls: [] },
          { id: 'leidian_bdzyyp', name: '雷电步道自由跑', price: undefined, dockingId: '', sourceId: '', calcType: 'TS', needPassword: true, enabled: true, enabledSource: true, announcement: '', urls: [] },
          { id: 'leidian_lejian', name: '乐健体育', price: undefined, dockingId: '', sourceId: '', calcType: 'TS', needPassword: true, enabled: true, enabledSource: true, announcement: '', urls: [] },
          { id: 'leidian_bdlr', name: '步道人脸跑', price: undefined, dockingId: '', sourceId: '', calcType: 'TS', needPassword: true, enabled: true, enabledSource: true, announcement: '', urls: [] },
          { id: 'leidian_wugan', name: '步道无感抓拍', price: undefined, dockingId: '', sourceId: '', calcType: 'TS', needPassword: true, enabled: true, enabledSource: true, announcement: '', urls: [] },
          { id: 'leidian_wxmini', name: '步道微信小程序', price: undefined, dockingId: '', sourceId: '', calcType: 'TS', needPassword: true, enabled: true, enabledSource: true, announcement: '', urls: [] }
        ]
      }
    } else {
      // 动态类型初始化：等待后端加载
      formData[app.code] = {
        dynamicList: []
      }
    }
  }
})

// === 动态项目的方法 ===

// 雷电专用：添加URL
const addLeidianUrl = (item: any) => {
  if (!item.urls) {
    item.urls = []
  }
  item.urls.push({ name: '', url: '' })
}

// 雷电专用：删除URL
const removeLeidianUrl = (item: any, index: number) => {
  item.urls?.splice(index, 1)
}

const addDynamicApp = (code: string) => {
  formData[code].dynamicList?.push({
    id: generateId(),
    name: '新运动项目',
    price: undefined,
    dockingId: '',
    sourceId: '',
    calcType: 'TS',
    needPassword: true,
    enabled: true,
    enabledSource: true,
    announcement: ''
  })
}

const removeDynamicApp = (code: string, index: number) => {
  formData[code].dynamicList?.splice(index, 1)
}

// === 通用加载与保存 ===
const loadData = async () => {
  try {
    const res = await http.get('/system/config/sports')
    const serverData = res.data

    for (const code in serverData) {
      if (!formData[code]) continue

      const serverItem = serverData[code]

      // 雷电系列：后端返回 leidian，里面有四个子项目（兼容旧格式）
      if (code === 'leidian') {
        // 新格式：leidianList
        if (serverItem.leidianList) {
          const list = serverItem.leidianList.map((item: any) => ({
            id: item.id || generateId(),
            name: item.name,
            price: item.price,
            dockingId: item.dockingId || '',
            calcType: 'TS' as const,
            announcement: item.announcement || '',
            urls: item.urls || []
          }))
          // 补充默认项目（兼容旧配置，自动增加 v7 的两个项目）
          const defaultItems = [
            { id: 'leidian_bdlp', name: '雷电步道乐跑' },
            { id: 'leidian_bdzyyp', name: '雷电步道自由跑' },
            { id: 'leidian_lejian', name: '乐健体育' },
            { id: 'leidian_bdlr', name: '步道人脸跑' },
            { id: 'leidian_wugan', name: '步道无感抓拍' },
            { id: 'leidian_wxmini', name: '步道微信小程序' }
          ]
          defaultItems.forEach((defaultItem) => {
            if (!list.some((i: any) => i.id === defaultItem.id)) {
              list.push({
                id: defaultItem.id,
                name: defaultItem.name,
                price: undefined,
                announcement: '',
                urls: []
              })
            }
          })
          const facePrice = list.find((item: any) => item.id === 'leidian_bdlr')?.price
          if (facePrice !== undefined) {
            for (const id of ['leidian_wugan', 'leidian_wxmini']) {
              const item = list.find((entry: any) => entry.id === id)
              if (item && item.price === undefined) item.price = facePrice
            }
          }
          formData[code] = { dynamicList: list }
        }
        // 旧格式：直接是 leidian 对象，保留前端默认的四个子项目
        continue
      }

      if (code === 'shandian') {
        formData[code] = {
          ...formData[code],
          lightningList: normalizeLightningProjects(serverItem.lightningList)
        }
        continue
      }

      if (code === 'killer_sports') {
        formData[code] = {
          ...formData[code],
          basePrice: toNumberOrUndefined(serverItem.basePrice),
          announcement: serverItem.announcement || '',
          priceMultiplier: toNumberOrUndefined(serverItem.priceMultiplier),
          highestLevel: toNumberOrUndefined(serverItem.highestLevel) ?? 0.15
        }
        continue
      }

      // 鲸鱼系列：后端返回 whaleList
      if (code === 'whale_group' && serverItem.whaleList) {
        formData[code] = {
          dynamicList: serverItem.whaleList.map((item: any) => ({
            id: item.id || item.code || generateId(),
            name: item.name,
            dockingId: item.code || item.dockingId || '',
            sourceId: item.sourceId || '',
            price: item.price,
            calcType: (item.calcType as 'TS' | 'KM') || 'TS',
            needPassword: item.needPassword ?? true,
            enabled: item.enabled ?? true,
            enabledSource: item.enabledSource ?? false,
            announcement: item.announcement || ''
          }))
        }
        continue
      }

      // 其他标准项目：直接合并（排除动态类型的项目）
    }
  } catch {
    // ignore
  }
}

const handleSave = async (code: string) => {
  const currentAppInfo = appList.find((a) => a.code === code)
  const currentConfig = formData[code]

  // === 针对标准项目的校验 ===
  if (currentAppInfo?.type === 'standard') {
    // 杀手运动特殊校验
    if (code === 'killer_sports') {
      if (currentConfig.basePrice === undefined) {
        return Message.warning('请填写杀手基础价格')
      }
      if (currentConfig.priceMultiplier === undefined) {
        return Message.warning('请填写价格倍数')
      }
      if ((currentConfig.highestLevel ?? 0) <= 0) {
        return Message.warning('请填写大于 0 的本站最高等级')
      }
    }
    if (code === 'shandian') {
      const lightningList = currentConfig.lightningList || []
      for (let i = 0; i < lightningList.length; i++) {
        const item = lightningList[i]
        if (item.basePrice === undefined) {
          return Message.warning(`请填写${item.name}基础价格`)
        }
      }
    }
    // 其他标准项目：基础价格校验
  } else if (currentAppInfo?.type === 'dynamic') {
    const list = currentConfig.dynamicList || []
    if (list.length === 0) {
      return Message.warning(`请至少添加一个${currentAppInfo.groupName || ''}运动项目`)
    }
    if (code === 'leidian') {
      for (let i = 0; i < list.length; i++) {
        const item = list[i]
        if (!item.name) {
          return Message.warning(`第 ${i + 1} 项：请填写项目名称`)
        }
        if (item.price === undefined) {
          return Message.warning(`第 ${i + 1} 项：请填写价格`)
        }
      }
    } else if (code === 'whale_group') {
      for (let i = 0; i < list.length; i++) {
        const item = list[i]
        if (!item.name) {
          return Message.warning(`第 ${i + 1} 项：请填写项目名称`)
        }
        if (!item.dockingId) {
          return Message.warning(`第 ${i + 1} 项：请填写项目代码`)
        }
        if (!item.sourceId) {
          return Message.warning(`第 ${i + 1} 项：请填写源项目ID`)
        }
        if (item.price === undefined) {
          return Message.warning(`第 ${i + 1} 项：请填写单价`)
        }
      }
    } else {
      for (let i = 0; i < list.length; i++) {
        const item = list[i]
        if (!item.name) {
          return Message.warning(`第 ${i + 1} 项：请填写项目名称`)
        }
        if (item.price === undefined) {
          return Message.warning(`第 ${i + 1} 项：请填写价格`)
        }
        if (!item.dockingId) {
          return Message.warning(`第 ${i + 1} 项：请填写对接ID`)
        }
      }
    }
  }

  saving.value = true
  try {
    // 针对雷电系列：保存时将 dynamicList 转回 leidianList 格式
    let saveData = { code, config: currentConfig }
    if (code === 'killer_sports') {
      saveData = {
        code,
        config: {
          basePrice: currentConfig.basePrice,
          announcement: currentConfig.announcement || '',
          priceMultiplier: currentConfig.priceMultiplier,
          highestLevel: currentConfig.highestLevel
        }
      }
    } else if (code === 'shandian' && currentConfig.lightningList) {
      saveData = {
        code,
        config: {
          lightningList: currentConfig.lightningList.map((item) => ({
            id: item.id,
            name: item.name,
            basePrice: item.basePrice,
            announcement: item.announcement || ''
          }))
        }
      }
    }
    if (code === 'leidian' && currentConfig.dynamicList) {
      saveData = {
        code,
        config: {
          leidianList: currentConfig.dynamicList.map((item) => ({
            id: item.id,
            name: item.name,
            price: item.price,
            dockingId: item.dockingId || '',
            calcType: item.calcType || 'TS',
            needPassword: item.needPassword ?? true,
            supportQuery: item.supportQuery ?? true,
            enabled: item.enabled ?? true,
            enabledSource: item.enabledSource ?? false,
            announcement: item.announcement || '',
            urls: item.urls || []
          }))
        }
      }
    } else if (code === 'whale_group' && currentConfig.dynamicList) {
      saveData = {
        code,
        config: {
          whaleList: currentConfig.dynamicList.map((item) => ({
            id: item.id,
            name: item.name,
            code: item.dockingId,
            sourceId: item.sourceId,
            price: item.price,
            calcType: item.calcType,
            enabled: item.enabled,
            enabledSource: item.enabledSource,
            needPassword: item.needPassword,
            announcement: item.announcement
          }))
        }
      } as any
    }

    const res = await http.post('/system/config/sports/save', saveData)
    Message.success(res.message || `${currentAppInfo?.name} 配置保存成功`)
  } catch {
    // ignore
  } finally {
    saving.value = false
  }
}

onMounted(() => loadData())
</script>

<style scoped lang="scss">
.sports-config-container {
  min-height: calc(100vh - 120px);
  padding: 16px;
  overflow-y: auto;

  /* 常规表单控制：PC端最大600px */
  .responsive-form {
    width: 100%;
    max-width: 600px;
    margin-top: 20px;
  }

  .full-width-input { width: 100%; }

  .lightning-project-list {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 12px;
    margin-bottom: 16px;
  }

  .lightning-project-item {
    padding: 12px;
    background: var(--color-fill-1);
    border: 1px solid var(--color-border-2);
    border-radius: 6px;

    &__title {
      margin-bottom: 10px;
      font-weight: 600;
      color: var(--color-text-1);
    }
  }

  /* ========== 动态分组样式 ========== */
  .dynamic-group-container {
    width: 100%;
    max-width: 900px; /* 动态组界面较宽，放宽最大宽度 */
    margin-top: 10px;

    .dynamic-header {
      margin-bottom: 16px;

      .dynamic-tip {
        font-size: 13px;
        color: var(--color-text-3);
      }
    }

    .dynamic-card-item {
      padding: 16px;
      margin-bottom: 16px;
      background: var(--color-fill-1);
      border: 1px solid var(--color-border-2);
      border-radius: 8px;
      transition: all 0.3s;

      &:hover {
        border-color: var(--color-primary-light-3);
        box-shadow: 0 2px 8px rgb(0 0 0 / 5%);
      }

      .card-title-bar {
        display: flex;
        align-items: center;
        justify-content: space-between;
        padding-bottom: 12px;
        margin-bottom: 16px;
        border-bottom: 1px dashed var(--color-border-3);

        .item-index {
          font-size: 16px;
          font-weight: 600;
          color: var(--color-text-1);
        }
      }

      /* 覆盖表单底部边距，使UI更紧凑 */
      :deep(.arco-form-item) {
        margin-bottom: 12px;
      }
    }

    .add-dynamic-btn {
      height: 48px;
      margin-bottom: 24px;
    }

    .save-action-bar {
      max-width: 600px; /* 保存按钮与上方常规表单对齐 */
      padding-top: 20px;
      border-top: 1px solid var(--color-border-2);
    }
  }

  /* ========== URL 列表样式 ========== */
  .url-list-container { width: 100%; }

  .url-item {
    padding: 12px;
    margin-bottom: 12px;
    background: var(--color-fill-2);
    border-radius: 4px;

    .url-flex-box {
      display: flex;
      gap: 10px;
      align-items: center;

      .flex-item-name { flex: 1; }
      .flex-item-url { flex: 2; }
      .flex-item-btn { flex-shrink: 0; }
      .mobile-only-text { display: none; }
    }
  }

  /* ========== 手机端适配 (< 576px) ========== */
  @media screen and (width <= 576px) {
    .sports-config-container {
      padding: 8px;
    }

    /* URL列表垂直堆叠 */
    .url-item .url-flex-box {
      flex-direction: column;
      gap: 8px;
      align-items: stretch;

      .flex-item-name,
      .flex-item-url,
      .flex-item-btn {
        width: 100%;
      }

      .mobile-only-text {
        display: inline-block;
        margin-left: 5px;
      }
    }

    /* 动态组适配 */
    .dynamic-card-item {
      padding: 12px;
    }

    .lightning-project-list {
      grid-template-columns: 1fr;
    }

    .full-width-btn {
      width: 100%;
    }
  }
}
</style>
