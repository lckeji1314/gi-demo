<template>
  <a-drawer
    :visible="visible"
    :title="mode === 'view' ? '查看跑区' : '新建跑区'"
    :width="isMobile ? '100%' : '820px'"
    :footer="false"
    :unmount-on-close="false"
    @update:visible="(val) => !val && close()"
  >
    <div class="keep-zone-drawer">
      <div class="zone-toolbar">
        <a-input v-model="zoneName" :disabled="mode === 'view'" placeholder="跑区名称" allow-clear />
        <div class="zone-toolbar__right">
          <a-radio-group v-if="mode === 'create'" v-model="oneWay" type="button" size="small">
            <a-radio :value="false">无方向</a-radio>
            <a-radio :value="true">单方向</a-radio>
          </a-radio-group>
          <a-tag color="arcoblue">{{ distanceText }}</a-tag>
        </div>
      </div>

      <a-alert
        v-if="!canLoadMap"
        type="warning"
        show-icon
        class="zone-alert"
      >
        未配置高德地图 Key，地图暂不可用；仍可用下方坐标表手动录入。
      </a-alert>

      <a-select
        v-if="mode === 'create'"
        v-model="selectedTipValue"
        allow-search
        allow-clear
        :filter-option="false"
        :loading="tipLoading"
        placeholder="搜索地点作为起点"
        class="zone-search"
        @search="searchTip"
        @change="(v) => handleTipChange(v as string)"
      >
        <a-option v-for="item in tipOptions" :key="item.value" :value="item.value" :label="item.label" />
      </a-select>

      <div ref="mapRef" class="zone-map" :class="{ 'is-disabled': !mapReady }">
        <div v-if="!mapReady" class="zone-map-empty">
          <div>{{ canLoadMap ? '地图加载中' : '地图未启用' }}</div>
          <span>坐标表可继续编辑</span>
        </div>
        <div v-else-if="mode === 'create'" class="zone-map-status">
          {{ mapStatusText }}
        </div>
      </div>

      <div class="zone-action-bar">
        <a-space wrap>
          <a-button v-if="mode === 'create'" type="primary" @click="enableResetStart">
            <template #icon><IconLocation /></template>
            重选起点
          </a-button>
          <a-button v-if="mode === 'create'" :disabled="!mapReady || points.length < 2" @click="toggleLineEditor">
            <template #icon><IconEdit /></template>
            {{ editingLine ? '结束编辑' : '编辑路线' }}
          </a-button>
          <a-button v-if="mode === 'create'" @click="addManualPoint">
            <template #icon><IconPlus /></template>
            坐标点
          </a-button>
          <a-button v-if="mode === 'create'" :disabled="points.length < 2" @click="reversePoints">
            <template #icon><IconSwap /></template>
            反向
          </a-button>
          <a-button v-if="mode === 'create'" :disabled="points.length < 3" @click="connectStartEnd">
            <template #icon><IconLoop /></template>
            闭合
          </a-button>
          <a-popconfirm v-if="mode === 'create'" content="确认清空当前路线？" @ok="clearPoints">
            <a-button status="danger" :disabled="points.length === 0">
              <template #icon><IconDelete /></template>
              清空
            </a-button>
          </a-popconfirm>
        </a-space>
        <a-tag v-if="mode === 'view' && zonePaths.length > 1" color="purple">
          {{ zonePaths.length }} 段路线
        </a-tag>
      </div>

      <a-table
        class="point-table"
        :data="pointRows"
        :pagination="false"
        :bordered="{ cell: true }"
        size="small"
      >
        <template #columns>
          <a-table-column title="#" data-index="index" :width="56" align="center" />
          <a-table-column v-if="mode === 'view' && zonePaths.length > 1" title="路线" data-index="pathLabel" :width="76" align="center" />
          <a-table-column title="经度">
            <template #cell="{ record }">
              <a-input-number
                v-model="record.lng"
                :disabled="mode === 'view'"
                :precision="6"
                class="point-input"
                @change="updatePoint(record.pointIndex, 'lng', record.lng)"
              />
            </template>
          </a-table-column>
          <a-table-column title="纬度">
            <template #cell="{ record }">
              <a-input-number
                v-model="record.lat"
                :disabled="mode === 'view'"
                :precision="6"
                class="point-input"
                @change="updatePoint(record.pointIndex, 'lat', record.lat)"
              />
            </template>
          </a-table-column>
          <a-table-column v-if="mode === 'create'" title="操作" :width="84" align="center">
            <template #cell="{ record }">
              <a-button type="text" status="danger" size="small" @click="removePoint(record.pointIndex)">
                删除
              </a-button>
            </template>
          </a-table-column>
        </template>
      </a-table>

      <div v-if="mode === 'create'" class="drawer-footer">
        <a-button @click="close">取消</a-button>
        <a-button type="primary" :loading="saving" @click="submitZone">
          <template #icon><IconSave /></template>
          保存跑区
        </a-button>
      </div>
    </div>
  </a-drawer>
</template>

<script setup lang="ts">
import AMapLoader from '@amap/amap-jsapi-loader'
import { Message } from '@arco-design/web-vue'
import { computed, nextTick, ref, shallowRef, watch } from 'vue'
import { IconDelete, IconEdit, IconLocation, IconLoop, IconPlus, IconSave, IconSwap } from '@arco-design/web-vue/es/icon'
import http from '@/utils/http'

type ZoneMode = 'create' | 'view'

interface PointRow {
  lng: number
  lat: number
}

interface ZonePath {
  one_way: boolean
  dis: number
  points: PointRow[]
}

interface TipOption {
  value: string
  label: string
  name: string
  location: string
}

interface Props {
  isMobile?: boolean
  platform?: string
}

defineOptions({ name: 'KeepZoneDrawer' })

const props = withDefaults(defineProps<Props>(), {
  isMobile: false,
  platform: 'keep'
})

const emit = defineEmits<{
  (e: 'add-zone', zone: any): void
}>()

const AMAP_KEY = '39142dedbd08b778cb7d21d7b2d72ff4'
const AMAP_SECURITY_CODE = 'dbef9a465dab5edcabe2df8f41bfd0fb'
const AMAP_PLUGINS = ['AMap.ToolBar', 'AMap.Scale', 'AMap.MapType', 'AMap.PolylineEditor']

const visible = ref(false)
const mode = ref<ZoneMode>('create')
const saving = ref(false)
const zoneName = ref('')
const zoneRemark = ref('')
const oneWay = ref(true)
const points = ref<PointRow[]>([])
const zonePaths = ref<ZonePath[]>([])
const tipLoading = ref(false)
const tipOptions = ref<TipOption[]>([])
const selectedTipValue = ref('')
const editingLine = ref(false)
const resettingStart = ref(false)
const mapRef = ref<HTMLDivElement | null>(null)
const mapReady = ref(false)
const suppressMapSync = ref(false)

const AMapIns = shallowRef<any>(null)
const map = shallowRef<any>(null)
const polyline = shallowRef<any>(null)
const editor = shallowRef<any>(null)
const extraViewLines = shallowRef<any[]>([])

const canLoadMap = computed(() => Boolean(AMAP_KEY))
const mapStatusText = computed(() => {
  if (resettingStart.value) return '点击地图设置新的起点'
  if (editingLine.value) return '路线编辑中'
  return points.value.length ? '点击地图继续加点' : '先搜索地点或点击地图'
})
const pointRows = computed(() => {
  if (mode.value === 'view' && zonePaths.value.length > 1) {
    let index = 0
    return zonePaths.value.flatMap((path, pathIndex) =>
      path.points.map((item) => ({
        ...item,
        index: index += 1,
        pathIndex,
        pathLabel: `路线 ${pathIndex + 1}`,
        pointIndex: -1
      }))
    )
  }
  return points.value.map((item, index) => ({ ...item, index: index + 1, pathIndex: 0, pathLabel: '路线 1', pointIndex: index }))
})
const distanceText = computed(() => {
  const distance = mode.value === 'view' && zonePaths.value.length > 1
    ? zonePaths.value.reduce((sum, item) => sum + (Number(item.dis) || getDistance(item.points)), 0)
    : getDistance(points.value)
  if (!distance) return '0 米'
  return distance >= 1000 ? `${(distance / 1000).toFixed(2)} 公里` : `${Math.round(distance)} 米`
})

const resolveAMap = async () => {
  if (AMapIns.value) return AMapIns.value
  ;(window as any)._AMapSecurityConfig = { securityJsCode: AMAP_SECURITY_CODE }
  return AMapLoader.load({
    key: AMAP_KEY,
    version: '2.0',
    plugins: AMAP_PLUGINS
  })
}

const loadMap = async () => {
  if (map.value) {
    mapReady.value = true
    setTimeout(() => {
      map.value?.resize?.()
      if (mode.value === 'view') renderViewPaths()
      else syncPolyline(false)
    }, 0)
    return
  }
  if (!mapRef.value) return
  try {
    const AMap = await resolveAMap()
    AMapIns.value = AMap
    map.value = new AMap.Map(mapRef.value, {
      center: [116.397428, 39.90923],
      resizeEnable: true,
      zoom: 15
    })
    map.value.addControl(new AMap.ToolBar())
    map.value.addControl(new AMap.Scale())
    map.value.addControl(new AMap.MapType())
    polyline.value = new AMap.Polyline({
      path: [],
      isOutline: true,
      outlineColor: '#ffffff',
      borderWeight: 2,
      strokeColor: '#165dff',
      strokeOpacity: 0.9,
      strokeWeight: 6,
      lineJoin: 'round',
      lineCap: 'round',
      zIndex: 50,
      showDir: oneWay.value
    })
    map.value.add(polyline.value)
    polyline.value.hide?.()
    editor.value = new AMap.PolylineEditor(map.value, polyline.value)
    ;['adjust', 'addnode', 'removenode', 'end'].forEach((eventName) => {
      editor.value.on(eventName, syncPointsFromMap)
    })
    map.value.on('click', (event: any) => {
      if (mode.value !== 'create') return
      const lng = event.lnglat.getLng()
      const lat = event.lnglat.getLat()
      if (resettingStart.value) {
        resetStartPoint(lng, lat)
        resettingStart.value = false
        return
      }
      addPoint(lng, lat)
    })
    mapReady.value = true
  } catch {
    mapReady.value = false
    Message.warning('地图加载失败，可使用坐标表继续')
  }
}

const toLngLat = (item: PointRow) => {
  if (!AMapIns.value) return [item.lng, item.lat]
  return new AMapIns.value.LngLat(item.lng, item.lat)
}

const clearExtraViewLines = () => {
  if (extraViewLines.value.length) {
    map.value?.remove?.(extraViewLines.value)
  }
  extraViewLines.value = []
}

const fitCurrentLine = () => {
  const lines = [polyline.value, ...extraViewLines.value].filter(Boolean)
  if (lines.length) {
    map.value?.setFitView(lines, false, [42, 42, 42, 42])
  }
}

const syncPolyline = (fit = true) => {
  if (!polyline.value || !AMapIns.value) return
  polyline.value.setOptions({ showDir: oneWay.value })
  polyline.value.setPath(points.value.map(toLngLat))
  if (points.value.length) {
    polyline.value.show?.()
    if (fit) fitCurrentLine()
  } else {
    polyline.value.hide?.()
  }
}

const renderViewPaths = () => {
  clearExtraViewLines()
  if (!map.value || !AMapIns.value || zonePaths.value.length <= 1) {
    syncPolyline()
    return
  }
  const lines = zonePaths.value.slice(1).map((path) => {
    const line = new AMapIns.value.Polyline({
      path: path.points.map(toLngLat),
      isOutline: true,
      outlineColor: '#ffffff',
      borderWeight: 2,
      strokeColor: '#00b42a',
      strokeOpacity: 0.85,
      strokeWeight: 5,
      lineJoin: 'round',
      lineCap: 'round',
      zIndex: 40,
      showDir: path.one_way
    })
    return line
  })
  extraViewLines.value = lines
  map.value.add(lines)
  syncPolyline(false)
  fitCurrentLine()
}

const syncPointsFromMap = () => {
  if (suppressMapSync.value || !polyline.value || mode.value !== 'create') return
  points.value = polyline.value.getPath().map((item: any) => ({
    lng: Number(item.getLng().toFixed(6)),
    lat: Number(item.getLat().toFixed(6))
  }))
}

const addPoint = (lng: number, lat: number) => {
  points.value.push({ lng: Number(Number(lng).toFixed(6)), lat: Number(Number(lat).toFixed(6)) })
  syncPolyline()
}

const resetStartPoint = (lng: number, lat: number) => {
  zoneRemark.value = zoneRemark.value || zoneName.value || '手动创建'
  points.value = [
    { lng: Number(Number(lng).toFixed(6)), lat: Number(Number(lat).toFixed(6)) },
    { lng: Number((Number(lng) + 0.001).toFixed(6)), lat: Number(Number(lat).toFixed(6)) }
  ]
  syncPolyline()
}

const addManualPoint = () => {
  const last = points.value[points.value.length - 1]
  if (last) {
    addPoint(last.lng + 0.001, last.lat)
    return
  }
  const center = map.value?.getCenter?.()
  addPoint(center?.getLng?.() ?? 116.397428, center?.getLat?.() ?? 39.90923)
}

const updatePoint = (index: number, field: 'lng' | 'lat', value: number) => {
  if (index < 0 || index >= points.value.length) return
  const next = [...points.value]
  next[index] = { ...next[index], [field]: Number(value) }
  points.value = next
  syncPolyline()
}

const removePoint = (index: number) => {
  if (index < 0) return
  points.value.splice(index, 1)
  syncPolyline()
}

const reversePoints = () => {
  points.value = [...points.value].reverse()
  syncPolyline()
}

const samePoint = (a: PointRow, b: PointRow) => Math.abs(a.lng - b.lng) < 0.000001 && Math.abs(a.lat - b.lat) < 0.000001

const connectStartEnd = () => {
  if (points.value.length < 3) return
  const first = points.value[0]
  const last = points.value[points.value.length - 1]
  if (!samePoint(first, last)) {
    points.value.push({ ...first })
    syncPolyline()
  }
}

const clearPoints = () => {
  suppressMapSync.value = true
  closeLineEditor()
  points.value = []
  selectedTipValue.value = ''
  resettingStart.value = false
  syncPolyline()
  nextTick(() => {
    suppressMapSync.value = false
  })
}

const openLineEditor = () => {
  if (!mapReady.value || !editor.value) {
    Message.warning('地图未加载，暂不能编辑路线')
    return
  }
  if (points.value.length < 2) {
    Message.warning('请先设置至少两个路线点')
    return
  }
  editor.value.open()
  editingLine.value = true
}

const closeLineEditor = () => {
  editor.value?.close()
  editingLine.value = false
}

const toggleLineEditor = () => {
  if (editingLine.value) closeLineEditor()
  else openLineEditor()
}

const enableResetStart = () => {
  if (!mapReady.value) {
    Message.warning('地图未加载，暂不能点选起点')
    return
  }
  closeLineEditor()
  resettingStart.value = true
}

const searchTip = async (query: string) => {
  if (!query) {
    tipOptions.value = []
    return
  }
  tipLoading.value = true
  try {
    const res: any = await http.post(`/whale/${props.platform}/search_tip`, { query })
    const list = res.data?.tips || res.data?.list || []
    tipOptions.value = list
      .filter((item: any) => item.location)
      .map((item: any, index: number) => ({
        value: `${item.id || item.name}-${index}`,
        label: item.district ? `${item.name} · ${item.district}` : item.name,
        name: item.name,
        location: item.location
      }))
  } catch {
    tipOptions.value = []
  } finally {
    tipLoading.value = false
  }
}

const handleTipChange = (value: string) => {
  const item = tipOptions.value.find((option) => option.value === value)
  if (!item?.location) return
  const [lng, lat] = item.location.split(',').map(Number)
  if (!Number.isFinite(lng) || !Number.isFinite(lat)) {
    Message.warning('该地点没有有效坐标')
    return
  }
  closeLineEditor()
  resettingStart.value = false
  zoneName.value = zoneName.value || item.name
  zoneRemark.value = item.name
  resetStartPoint(lng, lat)
  map.value?.setCenter([lng, lat])
}

const getDistance = (list: PointRow[]) => {
  if (list.length < 2) return 0
  if (polyline.value && mapReady.value && list === points.value) return polyline.value.getLength()
  let total = 0
  for (let i = 1; i < list.length; i += 1) {
    total += haversine(list[i - 1], list[i])
  }
  return total
}

const haversine = (a: PointRow, b: PointRow) => {
  const radius = 6371000
  const toRad = (value: number) => value * Math.PI / 180
  const dLat = toRad(b.lat - a.lat)
  const dLng = toRad(b.lng - a.lng)
  const lat1 = toRad(a.lat)
  const lat2 = toRad(b.lat)
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(lat1) * Math.cos(lat2) * Math.sin(dLng / 2) ** 2
  return 2 * radius * Math.asin(Math.sqrt(h))
}

const normalizePathPoints = (source: any) => {
  const raw = Array.isArray(source) ? source : []
  return raw
    .map((item: any) => {
      if (Array.isArray(item)) return { lng: Number(item[0]), lat: Number(item[1]) }
      return { lng: Number(item.lng ?? item.Lng ?? item.longitude), lat: Number(item.lat ?? item.Lat ?? item.latitude) }
    })
    .filter((item) => Number.isFinite(item.lng) && Number.isFinite(item.lat))
}

const normalizePaths = (source: any): ZonePath[] => {
  const rawPaths = Array.isArray(source?.paths)
    ? source.paths
    : (Array.isArray(source) ? source : [])
  return rawPaths
    .map((item: any) => {
      const pathPoints = normalizePathPoints(item?.points || item?.path || [])
      return {
        one_way: item?.one_way !== false,
        dis: Number(item?.dis || 0),
        points: pathPoints
      }
    })
    .filter((item: ZonePath) => item.points.length > 0)
}

const normalizeCreatedZone = (payload: any) => {
  const candidates = [
    payload?.zone,
    payload?.data?.zone,
    payload?.data,
    payload
  ].filter(Boolean)
  const source = candidates.find((item: any) => typeof item === 'object' && (item.zone_id || item.id || item.zoneId)) || candidates[0]
  if (typeof source === 'string' || typeof source === 'number') {
    return { zone_id: String(source), name: zoneName.value || '新建跑区' }
  }
  return {
    ...(typeof source === 'object' ? source : {}),
    zone_id: source?.zone_id || source?.id || source?.zoneId,
    name: source?.name || source?.zone_name || zoneName.value || '新建跑区'
  }
}

const openCreate = async () => {
  mode.value = 'create'
  visible.value = true
  zoneName.value = ''
  zoneRemark.value = ''
  oneWay.value = true
  selectedTipValue.value = ''
  tipOptions.value = []
  points.value = []
  zonePaths.value = []
  resettingStart.value = false
  clearExtraViewLines()
  await nextTick()
  await loadMap()
  closeLineEditor()
  syncPolyline(false)
}

const openView = async (zone: any) => {
  if (!zone?.zone_id) {
    Message.warning('请先选择跑区')
    return
  }
  mode.value = 'view'
  visible.value = true
  zoneName.value = zone.name || zone.zone_name || '跑区'
  zoneRemark.value = ''
  points.value = []
  zonePaths.value = []
  resettingStart.value = false
  closeLineEditor()
  clearExtraViewLines()
  await nextTick()
  await loadMap()
  try {
    const res: any = await http.post(`/whale/${props.platform}/zone/detail`, { zone_id: zone.zone_id })
    const data = res.data?.paths ? res.data : (res.data?.data || res.data || {})
    const paths = normalizePaths(data)
    zonePaths.value = paths
    const firstPath = paths[0] || { one_way: true, points: [] }
    oneWay.value = firstPath.one_way
    points.value = firstPath.points
    renderViewPaths()
  } catch {
    // 普通 Axios 请求错误已由响应拦截器提示。
  }
}

const close = () => {
  visible.value = false
  resettingStart.value = false
  closeLineEditor()
}

const submitZone = async () => {
  if (!zoneName.value) {
    Message.warning('请输入跑区名称')
    return
  }
  if (points.value.length < 2) {
    Message.warning('请至少设置两个路线点')
    return
  }
  if (oneWay.value && !samePoint(points.value[0], points.value[points.value.length - 1])) {
    Message.warning('单方向路线请先闭合起点和终点')
    return
  }
  saving.value = true
  try {
    const path = {
      one_way: oneWay.value,
      dis: Number(getDistance(points.value).toFixed(2)),
      points: points.value.map((item) => [item.lng, item.lat])
    }
    const payload: Record<string, any> = {
      name: zoneName.value || '未命名',
      remark: zoneRemark.value || zoneName.value || '手动创建',
      paths: [path]
    }
    const res: any = await http.post(`/whale/${props.platform}/zone/add`, payload)
    Message.success('跑区创建成功')
    emit('add-zone', normalizeCreatedZone(res.data))
    close()
  } finally {
    saving.value = false
  }
}

watch(oneWay, () => {
  syncPolyline(false)
})

defineExpose({ openCreate, openView })
</script>

<style scoped>
.keep-zone-drawer {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.zone-toolbar {
  display: flex;
  gap: 10px;
  align-items: center;
}

.zone-toolbar__right {
  display: flex;
  flex-shrink: 0;
  gap: 8px;
  align-items: center;
}

.zone-alert,
.zone-search {
  width: 100%;
}

.zone-map {
  position: relative;
  width: 100%;
  height: 380px;
  overflow: hidden;
  background: var(--color-fill-2);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
}

.zone-map.is-disabled {
  background:
    linear-gradient(135deg, transparent 0 24%, rgb(255 255 255 / 28%) 24% 26%, transparent 26% 74%, rgb(255 255 255 / 28%) 74% 76%, transparent 76%),
    var(--color-fill-2);
  background-size: 24px 24px;
}

.zone-map-empty {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  color: var(--color-text-3);
  pointer-events: none;
}

.zone-map-empty div {
  font-size: 15px;
  color: var(--color-text-2);
}

.zone-map-status {
  position: absolute;
  top: 10px;
  right: 10px;
  z-index: 5;
  height: 28px;
  padding: 0 10px;
  font-size: 12px;
  line-height: 28px;
  color: var(--color-text-1);
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 4px;
  box-shadow: 0 4px 12px rgb(0 0 0 / 8%);
}

.zone-action-bar {
  display: flex;
  gap: 10px;
  align-items: center;
  justify-content: space-between;
}

.point-table {
  width: 100%;
}

.point-input {
  width: 100%;
}

.drawer-footer {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  padding-top: 4px;
}

@media screen and (width <= 576px) {
  .zone-toolbar,
  .zone-action-bar {
    flex-direction: column;
    align-items: stretch;
  }

  .zone-toolbar__right {
    justify-content: space-between;
  }

  .zone-map {
    height: 310px;
  }
}
</style>
