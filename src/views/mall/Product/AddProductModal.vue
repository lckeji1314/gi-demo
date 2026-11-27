<template>
  <a-modal
    v-model:visible="visible"
    :title="title"
    width="calc(100% - 20px)"
    :modal-style="{ maxWidth: '700px' }"
    :mask-closable="false"
    @before-ok="save"
    @close="close"
  >
    <a-spin :loading="formLoading">
      <a-form ref="formRef" :model="form" :rules="rules" size="medium" auto-label-width>
        <a-row :gutter="16">
          <a-col :span="24">
            <a-form-item label="选择商品" field="cid" required>
              <a-select
                v-model="form.cid"
                filterable
                allow-search
                :filter-option="false"
                :options="filteredProductOptions"
                :virtual-list-props="virtualListProps"
                placeholder="请选择商品，支持搜索"
                :disabled="isEdit"
                style="width: 100%"
                @search="onProductSearch"
                @popup-visible-change="onPopupVisibleChange"
                @change="(val: any) => onCidChange(val as number)"
              >
                <template #label="{ data }">
                  <div style="display:flex;align-items:center;">
                    <span v-if="data.isPledge" class="gi-badge-gold">密价</span>
                    <span>{{ data.label }}</span>
                  </div>
                </template>

                <template #option="{ data }">
                  <div class="product-select-option" :class="{ 'product-select-option--active': data.value === form.cid }">
                    <div class="product-select-option__name">
                      <span v-if="data.isPledge" class="gi-badge-gold">密价</span>
                      {{ data.name }}
                    </div>
                    <span class="product-select-option__price">¥{{ data.price }}</span>
                  </div>
                </template>
              </a-select>
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="16">
          <a-col :span="24">
            <a-form-item label="课程名称" field="agent_class_name" required>
              <a-input
                v-model.trim="form.agent_class_name"
                placeholder="选择商品后自动填充，可修改"
                allow-clear
                :max-length="255"
                show-word-limit
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="16">
          <a-col :xs="24" :sm="8">
            <a-form-item label="排序" field="sort">
              <a-input-number v-model="form.sort" :min="0" :step="1" style="width: 100%;" />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="8">
            <a-form-item label="销量" field="sales">
              <a-input-number v-model="form.sales" :min="0" :step="1" style="width: 100%;" />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="8">
            <a-form-item label="状态" field="agent_class_status">
              <a-radio-group v-model="form.agent_class_status" type="button">
                <a-radio :value="1">启用</a-radio>
                <a-radio :value="0">禁用</a-radio>
              </a-radio-group>
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="16">
          <a-col :span="24">
            <a-form-item label="售价" field="agent_class_price" required>
              <a-input-number
                v-model="form.agent_class_price"
                :placeholder="minPriceHint"
                :min="0"
                :precision="2"
                :step="1"
                style="width: 100%;"
              >
                <template #prefix>¥</template>
              </a-input-number>
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="16">
          <a-col :span="24">
            <a-form-item label="选择图片" field="agent_class_image">
              <div v-if="!showGallery" class="gallery-picker__trigger">
                <a-button type="outline" size="small" :loading="galleryLoading" @click="toggleGallery">
                  <template #icon><IconImage /></template>
                  {{ form.agent_class_image ? '重新选择图片' : '选择图片' }}
                </a-button>
                <span v-if="form.agent_class_image" class="gallery-picker__current">
                  已选：
                  <a-image
                    :src="thumbUrl(form.agent_class_image, 128)"
                    alt="已选商品图片"
                    width="40"
                    height="40"
                    fit="cover"
                    style=" vertical-align: middle;border-radius: 4px;"
                    :preview-popup-height="300"
                    :preview-props="{ src: form.agent_class_image }"
                  />
                  <a-link @click="form.agent_class_image = ''">清除</a-link>
                </span>
              </div>
              <div v-else class="gallery-picker">
                <div class="gallery-picker__header">
                  <span class="gallery-picker__count">{{ galleryList.length }} 张图片</span>
                  <a-button type="text" size="mini" @click="showGallery = false">
                    <IconClose />收起
                  </a-button>
                </div>
                <div class="gallery-picker__list">
                  <div
                    v-for="item in galleryList"
                    :key="item.filename"
                    class="gallery-picker__item"
                    :class="{ 'gallery-picker__item--selected': form.agent_class_image === item.filePath }"
                    @click="selectImage(item)"
                  >
                    <img :src="thumbUrl(item.filePath, 128)" :alt="item.filename" loading="lazy" />
                    <div v-if="form.agent_class_image === item.filePath" class="gallery-picker__check">
                      <IconCheck />
                    </div>
                  </div>
                  <div v-if="galleryLoading" class="gallery-picker__loading">
                    <a-spin />
                  </div>
                </div>
                <div v-if="!galleryList.length && !galleryLoading" class="gallery-picker__empty">
                  暂无图片，请先上传
                </div>
              </div>
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="16">
          <a-col :span="24">
            <a-form-item label="课程说明" field="agent_class_content">
              <a-textarea
                v-model.trim="form.agent_class_content"
                placeholder="选择商品后自动填充说明，可修改"
                allow-clear
                :max-length="2000"
                :auto-size="{ minRows: 3, maxRows: 6 }"
                show-word-limit
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
        </a-row>
      </a-form>
    </a-spin>
  </a-modal>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { GalleryItem } from '@/apis/file'
import type { UserClassItem } from '@/apis/mall/type'
import { IconCheck, IconClose, IconImage } from '@arco-design/web-vue/es/icon'
import { getGalleryList } from '@/apis/file'
import { mallAPI } from '@/apis/mall'
import http from '@/utils/http'
import { thumbUrl } from '@/utils/thumb'

defineOptions({ name: 'AddProductModal' })

const props = defineProps<{
  products?: ProductOption[]
}>()

const emit = defineEmits<{
  (e: 'save-success'): void
}>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const formLoading = ref(false)
const productsLoading = ref(false)
const galleryLoading = ref(false)
const showGallery = ref(false)

const productSearch = ref('')

// 商品列表（从 /order/products?categoryId=all 获取）
interface ProductOption {
  cid: number
  name: string
  is_pledge?: boolean
  price: string
  content: string
  fenlei: string
  detailLoaded?: boolean
}
const productOptions = ref<ProductOption[]>([])
let productDetailRequestSeq = 0
const productMap = computed(() => {
  const m = new Map<number, ProductOption>()
  const list = props.products ?? productOptions.value
  for (const p of list) {
    m.set(p.cid, p)
  }
  return m
})

const form = reactive({
  id: 0,
  cid: undefined as number | undefined,
  sort: 0,
  sales: 0,
  agent_class_name: '',
  agent_class_price: undefined as number | undefined,
  agent_class_status: 1 as 0 | 1,
  agent_class_image: '',
  agent_class_content: ''
})

const resetForm = () => {
  form.id = 0
  form.cid = undefined
  form.sort = 0
  form.sales = 0
  form.agent_class_name = ''
  form.agent_class_price = undefined
  form.agent_class_status = 1
  form.agent_class_image = ''
  form.agent_class_content = ''
}

const filteredProductOptions = computed(() => {
  const keyword = productSearch.value.trim().toLowerCase()
  let matches = props.products ?? productOptions.value

  if (keyword) {
    matches = matches.filter((p) => p.name.toLowerCase().includes(keyword))
  }

  return matches.map((p) => ({
    ...p,
    value: p.cid,
    label: p.name,
    isPledge: !!p.is_pledge
  }))
})

// 新增虚拟滚动配置（不传 data，交由 a-select 内部处理）
const virtualListProps = computed(() => ({
  height: Math.min(320, Math.max(filteredProductOptions.value.length * 40, 48)),
  estimatedSize: 40
}))

function onProductSearch(val: string) {
  productSearch.value = val
}

function onPopupVisibleChange(isVisible: boolean) {
  if (!isVisible) {
    productSearch.value = ''
  }
}

const isEdit = computed(() => !!form.id)
const title = computed(() => (isEdit.value ? '编辑课程' : '新增课程'))

// 图库列表
const galleryList = ref<GalleryItem[]>([])

// 当前选中商品的最低售价提示
const minPriceHint = computed(() => {
  if (form.cid !== undefined && form.cid !== null) {
    const prod = productMap.value.get(form.cid)
    if (prod) {
      return `不能低于商品原价 ¥${prod.price}`
    }
  }
  return '请选择商品'
})

const rules: FormInstance['rules'] = {
  cid: [{ required: true, message: '请选择上架商品' }],
  agent_class_name: [{ required: true, message: '请填写课程名称' }],
  agent_class_price: [
    { required: true, message: '请输入售价' },
    {
      validator: (value: number, cb) => {
        if (value === undefined || value === null) {
          cb('请输入售价')
        } else if (value < 0) {
          cb('售价不能为负数')
        } else {
          cb()
        }
      }
    }
  ]
}

async function fetchProducts() {
  productsLoading.value = true
  try {
    const res: any = await http.get('/order/products', { categoryId: 'all' })
    if (res?.success && Array.isArray(res.data)) {
      productOptions.value = res.data.map((p: any) => ({
        cid: Number(p.cid),
        name: String(p.name || ''),
        price: String(p.price || '0'),
        content: '',
        fenlei: String(p.fenlei || '')
      }))
    }
  } catch {
    // ignore
  } finally {
    productsLoading.value = false
  }
}

async function loadProductDetail(cid: number) {
  const requestSeq = ++productDetailRequestSeq
  const prod = productMap.value.get(cid)
  if (!prod) return ''
  if (prod.detailLoaded) return prod.content

  try {
    const res: any = await http.get('/order/product/detail', { cid })
    if (requestSeq !== productDetailRequestSeq || form.cid !== cid) return prod.content

    const detail = res?.data ?? {}
    prod.content = String(detail.content ?? '')
    prod.detailLoaded = true

    if (!props.products?.length) {
      productOptions.value = productOptions.value.map((item) => item.cid === cid ? { ...item, ...prod } : item)
    }
    return prod.content
  } catch {
    return prod.content
  }
}

async function fetchGallery() {
  galleryLoading.value = true
  try {
    const res = await getGalleryList()
    galleryList.value = (res as any)?.data?.list || []
  } catch {
    galleryList.value = []
  } finally {
    galleryLoading.value = false
  }
}

function toggleGallery() {
  showGallery.value = !showGallery.value
  if (showGallery.value && galleryList.value.length === 0) {
    fetchGallery()
  }
}

async function onCidChange(cid: number | undefined) {
  if (cid === undefined || cid === null) return
  const prod = productMap.value.get(cid)
  if (!prod) return

  // 自动填充名称、说明
  form.agent_class_name = prod.name
  form.agent_class_content = ''

  // 售价默认为商品原价（不得低于原价）
  const basePrice = Number(prod.price) || 0
  form.agent_class_price = basePrice

  const content = await loadProductDetail(cid)
  if (form.cid === cid) {
    form.agent_class_content = content
  }
}

function selectImage(item: GalleryItem) {
  form.agent_class_image = item.filePath
}

const add = async () => {
  form.id = 0
  resetForm()
  showGallery.value = false
  galleryList.value = []
  if (!props.products?.length) {
    await fetchProducts()
  }
  visible.value = true
}

const edit = async (item: UserClassItem) => {
  formLoading.value = true
  try {
    if (!props.products?.length) {
      await fetchProducts()
    }

    form.id = item.id
    form.cid = Number(item.cid) || undefined
    form.sort = item.sort
    form.sales = Number(item.sales) || 0
    form.agent_class_name = item.agent_class_name
    form.agent_class_price = Number(item.agent_class_price)
    form.agent_class_status = Number(item.agent_class_status) === 1 ? 1 : 0
    form.agent_class_image = item.agent_class_image || ''
    form.agent_class_content = item.agent_class_content || ''

    showGallery.value = false
    galleryList.value = []

    visible.value = true
  } finally {
    formLoading.value = false
  }
}

const close = () => {
  formRef.value?.resetFields()
  resetForm()
  showGallery.value = false
  galleryList.value = []
}

const save = async () => {
  if (!formRef.value) return false
  const errors = await formRef.value.validate()
  if (errors) return false

  // 售价校验：不能低于商品原价
  if (form.cid !== undefined && form.cid !== null) {
    const prod = productMap.value.get(form.cid)
    if (prod) {
      const minPrice = Number(prod.price)
      if (form.agent_class_price !== undefined && form.agent_class_price !== null && form.agent_class_price < minPrice) {
        return false
      }
    }
  }

  try {
    const payload: Record<string, unknown> = {
      cid: String(form.cid ?? ''),
      sort: form.sort,
      sales: form.sales,
      agent_class_name: form.agent_class_name,
      agent_class_price: String(form.agent_class_price ?? '0.00'),
      agent_class_status: form.agent_class_status,
      agent_class_image: form.agent_class_image,
      agent_class_content: form.agent_class_content
    }

    if (isEdit.value) {
      payload.id = form.id
      await mallAPI.updateUserClass(payload as any)
    } else {
      await mallAPI.addUserClass(payload as any)
    }

    emit('save-success')
    return true
  } catch {
    return false
  }
}

defineExpose({ add, edit })
</script>

<style lang="scss" scoped>
.product-select-option {
  display: flex;
  gap: 8px;
  align-items: flex-start; /* 或者 center，看你的喜好 */
  justify-content: space-between;
  width: 100%;
  padding: 4px 0;
  cursor: pointer;

  /* 鼠标悬浮时高亮 */
  &:hover .product-select-option__name {
    color: rgb(var(--primary-6));
  }

  /* 选中状态下高亮并加粗 */
  &--active .product-select-option__name {
    font-weight: 600;
    color: rgb(var(--primary-6));
  }
}

.product-select-option__name {
  flex: 1;
  min-width: 0;
  line-height: 1.4;
  word-break: break-all;
  white-space: normal;
  transition: color 0.2s;
}

.product-select-option__price {
  flex-shrink: 0;
  margin-left: 8px;
  font-size: 12px;
  font-weight: 600;
  color: rgb(var(--danger-6));
  white-space: nowrap;
}

.gallery-picker__trigger {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
}

.gallery-picker__current {
  display: flex;
  gap: 8px;
  align-items: center;
  font-size: 13px;
  color: var(--color-text-3);
}

.gallery-picker {
  width: 100%;
}

.gallery-picker__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.gallery-picker__count {
  font-size: 12px;
  color: var(--color-text-3);
}

.gallery-picker__list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(72px, 1fr));
  gap: 8px;
  max-height: 240px;
  overflow-y: auto;
}

.gallery-picker__item {
  position: relative;
  aspect-ratio: 1;
  overflow: hidden;
  cursor: pointer;
  border: 2px solid transparent;
  border-radius: 6px;
  transition: border-color 0.2s;

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  &:hover {
    border-color: rgb(var(--primary-6));
  }

  &--selected {
    border-color: rgb(var(--primary-6));
  }
}

.gallery-picker__check {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 20px;
  color: #fff;
  background: rgb(var(--primary-6), 0.7);
}

.gallery-picker__loading,
.gallery-picker__empty {
  display: flex;
  grid-column: 1 / -1;
  align-items: center;
  justify-content: center;
  padding: 24px;
  font-size: 13px;
  color: var(--color-text-3);
}

.form-item-tip {
  display: flex;
  gap: 4px;
  align-items: center;
  margin-top: 6px;
  font-size: 12px;
  color: var(--color-text-3);

  &--readonly {
    color: var(--color-text-3);
  }
}

/* 黑金尊贵风徽章 */
.gi-badge-gold {
  display: inline-block;
  padding: 1px 6px;
  margin-right: 6px;
  font-size: 12px;
  font-weight: bold;
  line-height: 1.4;
  vertical-align: middle;
  color: #fff;
  text-shadow: 0 1px 1px rgb(0 0 0 / 10%);
  background: linear-gradient(135deg, #F9D423 0%, #FF4E50 100%);
  border-radius: 4px;
  box-shadow: 0 2px 4px rgb(255 78 80 / 20%);
}
</style>
