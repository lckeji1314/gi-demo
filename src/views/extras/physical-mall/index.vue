<template>
  <GiPageLayout margin>
    <div class="physical-shop-page">
      <section class="shop-main">
        <div class="shop-toolbar">
          <a-input v-model.trim="keyword" allow-clear placeholder="搜索实物商品" @press-enter="loadProducts">
            <template #prefix><IconSearch /></template>
          </a-input>
          <a-button type="primary" @click="loadProducts">
            <template #icon><IconSearch /></template>
            搜索
          </a-button>
        </div>

        <a-spin :loading="productLoading" class="shop-spin">
          <div v-if="products.length" class="product-grid">
            <article
              v-for="item in products"
              :key="item.id"
              class="product-card"
              :class="{ 'product-card--active': selectedProduct?.id === item.id }"
              @click="selectProduct(item)"
            >
              <div class="product-media">
                <a-carousel v-if="item.images?.length > 1" indicator-type="dot" show-arrow="hover">
                  <a-carousel-item v-for="img in item.images" :key="img">
                    <img :src="thumbUrl(img, 512)" :alt="item.name" loading="lazy" />
                  </a-carousel-item>
                </a-carousel>
                <img v-else-if="item.images?.length" :src="thumbUrl(item.images[0], 512)" :alt="item.name" loading="lazy" />
                <div v-else class="product-media__empty">
                  <IconImage />
                </div>
              </div>
              <div class="product-body">
                <div class="product-name">{{ item.name }}</div>
                <div class="product-desc">{{ item.description || '暂无商品说明' }}</div>
                <div class="product-meta">
                  <span class="money">¥{{ formatMoney(item.price) }}</span>
                  <a-tag :color="item.stock > 0 ? 'green' : 'gray'">库存 {{ item.stock }}</a-tag>
                </div>
              </div>
            </article>
          </div>
          <a-empty v-else description="暂无可购买的实物商品" />
        </a-spin>
      </section>

      <aside class="checkout-panel">
        <a-tabs v-model:active-key="sideTab" v-mobile-tabs class="gi-mobile-tabs" type="rounded">
          <a-tab-pane key="buy" title="下单">
            <div v-if="selectedProduct" class="selected-summary">
              <a-image
                v-if="selectedProduct.images?.length"
                :src="thumbUrl(selectedProduct.images[0], 128)"
                :alt="selectedProduct.name"
                width="72"
                height="72"
                fit="cover"
                class="summary-image"
                :preview-props="{ src: selectedProduct.images[0] }"
              />
              <div class="summary-text">
                <div class="product-name">{{ selectedProduct.name }}</div>
                <div class="product-desc">{{ selectedProduct.description || '暂无商品说明' }}</div>
                <div class="money">¥{{ formatMoney(selectedProduct.price) }}</div>
              </div>
            </div>
            <a-empty v-else description="请选择一个商品" />

            <a-form ref="orderFormRef" :model="orderForm" :rules="orderRules" layout="vertical" class="order-form">
              <a-form-item label="购买数量" field="quantity" required>
                <a-input-number
                  v-model="orderForm.quantity"
                  :min="1"
                  :max="selectedProduct?.stock || 999"
                  :precision="0"
                  mode="button"
                  style="width: 100%"
                />
              </a-form-item>
              <a-form-item label="收货人" field="consignee" required>
                <a-input v-model.trim="orderForm.consignee" allow-clear placeholder="请输入收货人姓名" />
              </a-form-item>
              <a-form-item label="联系电话" field="phone" required>
                <a-input v-model.trim="orderForm.phone" allow-clear placeholder="请输入联系电话" />
              </a-form-item>
              <a-form-item label="收货地址" field="address" required>
                <a-textarea v-model.trim="orderForm.address" allow-clear :auto-size="{ minRows: 2, maxRows: 4 }" placeholder="请输入详细地址" />
              </a-form-item>
              <a-form-item label="订单备注">
                <a-textarea v-model.trim="orderForm.remark" allow-clear :auto-size="{ minRows: 2, maxRows: 4 }" placeholder="可填写颜色、规格或其它备注" />
              </a-form-item>
            </a-form>

            <div class="checkout-total">
              <span>应付金额</span>
              <strong>¥{{ totalAmount }}</strong>
            </div>

            <a-space direction="vertical" fill>
              <a-button type="primary" long :disabled="!selectedProduct" :loading="submitting" @click="submitDirectOrder">
                <template #icon><IconGift /></template>
                立即下单并扣费
              </a-button>
              <a-button long :disabled="!selectedProduct" :loading="submitting" @click="submitPreOrder">
                <template #icon><IconEdit /></template>
                先拍下，等管理员改价
              </a-button>
            </a-space>
          </a-tab-pane>

          <a-tab-pane key="orders" title="我的订单">
            <div class="order-filter">
              <a-select v-model="orderQuery.status" allow-clear placeholder="订单状态">
                <a-option v-for="item in orderStatusOptions" :key="item.value" :value="item.value">{{ item.label }}</a-option>
              </a-select>
              <a-button @click="loadOrders">
                <template #icon><IconRefresh /></template>
              </a-button>
            </div>

            <a-spin :loading="orderLoading">
              <div v-if="orders.length" class="order-list">
                <article v-for="order in orders" :key="order.order_no" class="order-card">
                  <div class="order-card__top">
                    <div>
                      <div class="order-no">{{ order.order_no }}</div>
                      <div class="product-desc">{{ order.created_at }}</div>
                    </div>
                    <a-tag :color="getOrderStatus(order.status).color">{{ getOrderStatus(order.status).label }}</a-tag>
                  </div>
                  <div class="order-card__product">
                    <a-image v-if="order.product_image" :src="thumbUrl(order.product_image, 128)" :alt="order.product_name" width="56" height="56" fit="cover" class="summary-image" :preview-props="{ src: order.product_image }" />
                    <div class="order-card__name">
                      <strong>{{ order.product_name }}</strong>
                      <span>数量 {{ order.quantity }}</span>
                    </div>
                    <span class="money">¥{{ formatMoney(order.pay_amount) }}</span>
                  </div>
                  <div class="order-card__address">
                    {{ order.consignee }} · {{ order.phone }} · {{ order.address }}
                  </div>
                  <div v-if="order.tracking_no" class="logistics-line">
                    <IconSend /> {{ order.express_company || '快递' }} {{ order.tracking_no }}
                  </div>
                  <div v-if="order.after_sale_status" class="after-sale-line">
                    售后：{{ afterSaleText(order) }}<span v-if="order.after_sale_reply">，{{ order.after_sale_reply }}</span>
                  </div>
                  <a-space wrap class="order-card__actions">
                    <a-button v-if="order.status === 'pending_pay'" type="primary" size="small" @click="payOrder(order)">
                      <template #icon><IconCheckCircle /></template>
                      按改价付款
                    </a-button>
                    <a-button v-if="canApplyRefund(order)" size="small" @click="openAfterSale(order, 'refund')">
                      <template #icon><IconUndo /></template>
                      申请退款
                    </a-button>
                    <a-button v-if="canApplyReturn(order)" size="small" @click="openAfterSale(order, 'return')">
                      <template #icon><IconSwap /></template>
                      申请退货
                    </a-button>
                  </a-space>
                </article>
              </div>
              <a-empty v-else description="暂无实物订单" />
            </a-spin>
          </a-tab-pane>
        </a-tabs>
      </aside>
    </div>

    <a-modal
      v-model:visible="afterSaleModal.visible"
      :title="afterSaleModal.type === 'return' ? '申请退货' : '申请退款'"
      :mask-closable="false"
      @before-ok="submitAfterSale"
    >
      <a-form :model="afterSaleModal" layout="vertical">
        <a-form-item label="订单号">{{ afterSaleModal.order?.order_no }}</a-form-item>
        <a-form-item label="售后原因" required>
          <a-textarea v-model.trim="afterSaleModal.reason" :auto-size="{ minRows: 4, maxRows: 7 }" allow-clear placeholder="请说明退款/退货原因" />
        </a-form-item>
      </a-form>
    </a-modal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { PhysicalOrder, PhysicalOrderStatus, PhysicalProduct } from '@/apis/physical-mall'
import { Message } from '@arco-design/web-vue'
import {
  IconCheckCircle,
  IconEdit,
  IconGift,
  IconImage,
  IconRefresh,
  IconSearch,
  IconSend,
  IconSwap,
  IconUndo
} from '@arco-design/web-vue/es/icon'
import { computed, reactive, ref } from 'vue'
import { physicalMallStatusMap, userPhysicalMallAPI } from '@/apis/physical-mall'
import { thumbUrl } from '@/utils/thumb'

defineOptions({ name: 'ExtrasPhysicalMall' })

const formatMoney = (value?: string | number) => Number(value || 0).toFixed(2)
const getOrderStatus = (status: PhysicalOrderStatus) => physicalMallStatusMap[status] || { label: status, color: 'gray' }

const keyword = ref('')
const productLoading = ref(false)
const products = ref<PhysicalProduct[]>([])
const selectedProduct = ref<PhysicalProduct | null>(null)
const sideTab = ref<'buy' | 'orders'>('buy')
const submitting = ref(false)

const orderFormRef = ref<FormInstance>()
const orderForm = reactive({
  quantity: 1,
  consignee: '',
  phone: '',
  address: '',
  remark: ''
})

const orderRules = {
  consignee: [{ required: true, message: '请输入收货人' }],
  phone: [{ required: true, message: '请输入联系电话' }],
  address: [{ required: true, message: '请输入收货地址' }]
}

const totalAmount = computed(() => {
  const price = Number(selectedProduct.value?.price || 0)
  return (price * orderForm.quantity).toFixed(2)
})

const orders = ref<PhysicalOrder[]>([])
const orderLoading = ref(false)
const orderQuery = reactive<{ status?: PhysicalOrderStatus }>({ status: undefined })
const orderStatusOptions = Object.entries(physicalMallStatusMap).map(([value, item]) => ({ value, label: item.label }))

async function loadProducts() {
  productLoading.value = true
  try {
    const res = await userPhysicalMallAPI.getProducts({ page: 1, pageSize: 60, keyword: keyword.value || undefined })
    products.value = res.data.records
    if (!selectedProduct.value && products.value.length) {
      selectProduct(products.value[0])
    }
  } finally {
    productLoading.value = false
  }
}

async function loadOrders() {
  orderLoading.value = true
  try {
    const res = await userPhysicalMallAPI.getOrders({ page: 1, pageSize: 50, status: orderQuery.status })
    orders.value = res.data.records
  } finally {
    orderLoading.value = false
  }
}

function selectProduct(item: PhysicalProduct) {
  selectedProduct.value = item
  if (orderForm.quantity > item.stock) {
    orderForm.quantity = Math.max(1, item.stock)
  }
  sideTab.value = 'buy'
}

async function validateOrderForm() {
  if (!selectedProduct.value) {
    Message.warning('请先选择商品')
    return false
  }
  if (selectedProduct.value.stock <= 0) {
    Message.warning('商品库存不足')
    return false
  }
  const errors = await orderFormRef.value?.validate()
  if (errors) {
    return false
  }
  if (!orderForm.consignee.trim() || !orderForm.phone.trim() || !orderForm.address.trim()) {
    Message.warning('请完善收货信息')
    return false
  }
  orderForm.consignee = orderForm.consignee.trim()
  orderForm.phone = orderForm.phone.trim()
  orderForm.address = orderForm.address.trim()
  orderForm.remark = orderForm.remark.trim()
  return true
}

function buildOrderPayload() {
  return {
    product_id: selectedProduct.value!.id,
    quantity: Math.round(orderForm.quantity),
    consignee: orderForm.consignee,
    phone: orderForm.phone,
    address: orderForm.address,
    remark: orderForm.remark
  }
}

async function submitDirectOrder() {
  if (!(await validateOrderForm())) return
  submitting.value = true
  try {
    await userPhysicalMallAPI.createOrder(buildOrderPayload())
    Message.success('下单成功，已扣除余额')
    await Promise.all([loadProducts(), loadOrders()])
    sideTab.value = 'orders'
  } finally {
    submitting.value = false
  }
}

async function submitPreOrder() {
  if (!(await validateOrderForm())) return
  submitting.value = true
  try {
    await userPhysicalMallAPI.preorder(buildOrderPayload())
    Message.success('已拍下，等待管理员改价')
    await loadOrders()
    sideTab.value = 'orders'
  } finally {
    submitting.value = false
  }
}

async function payOrder(order: PhysicalOrder) {
  await userPhysicalMallAPI.payOrder(order.order_no)
  Message.success('付款成功')
  await Promise.all([loadProducts(), loadOrders()])
}

function canApplyRefund(order: PhysicalOrder) {
  return ['pending_ship', 'shipped'].includes(order.status) && !order.after_sale_status
}

function canApplyReturn(order: PhysicalOrder) {
  return ['shipped', 'completed'].includes(order.status) && !order.after_sale_status
}

const afterSaleModal = reactive({
  visible: false,
  type: 'refund' as 'refund' | 'return',
  order: null as PhysicalOrder | null,
  reason: ''
})

function openAfterSale(order: PhysicalOrder, type: 'refund' | 'return') {
  afterSaleModal.order = order
  afterSaleModal.type = type
  afterSaleModal.reason = ''
  afterSaleModal.visible = true
}

async function submitAfterSale(done: (closed: boolean) => void) {
  if (!afterSaleModal.order || !afterSaleModal.reason.trim()) {
    Message.warning('请填写售后原因')
    done(false)
    return
  }
  try {
    await userPhysicalMallAPI.applyAfterSale({
      order_no: afterSaleModal.order.order_no,
      type: afterSaleModal.type,
      reason: afterSaleModal.reason
    })
    Message.success('售后申请已提交')
    done(true)
    loadOrders()
  } catch {
    done(false)
  }
}

function afterSaleText(order: PhysicalOrder) {
  const type = order.after_sale_type === 'return' ? '退货' : '退款'
  const status = order.after_sale_status === 'pending' ? '待审核' : order.after_sale_status === 'approved' ? '已通过' : '已驳回'
  return `${type}${status}`
}

loadProducts()
loadOrders()
</script>

<style lang="scss" scoped>
.physical-shop-page {
  box-sizing: border-box;
  display: grid;
  grid-template-columns: minmax(0, 1fr) 380px;
  gap: 18px;
  width: 100%;
  min-width: 0;
  max-width: 100%;
  height: 100%;
  min-height: 0;
  overflow-x: hidden;
}

.shop-main,
.checkout-panel {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
}

.shop-main {
  display: flex;
  flex-direction: column;
}

.shop-toolbar {
  display: flex;
  gap: 10px;
  min-width: 0;
  margin-bottom: 16px;
}

.shop-toolbar :deep(.arco-input-wrapper),
.shop-toolbar :deep(.arco-input-outer),
.shop-toolbar :deep(.arco-btn) {
  max-width: 100%;
}

.shop-spin {
  width: 100%;
  min-height: 0;
  overflow: auto;
}

.product-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 14px;
  padding-right: 2px;
}

.product-card {
  overflow: hidden;
  cursor: pointer;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  transition: border-color 0.2s, box-shadow 0.2s, transform 0.2s;
}

.product-card:hover,
.product-card--active {
  border-color: rgb(var(--primary-5));
  box-shadow: 0 8px 24px rgb(15 23 42 / 8%);
  transform: translateY(-1px);
}

.product-media {
  aspect-ratio: 4 / 3;
  background: var(--color-fill-2);
}

.product-media img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

:deep(.arco-carousel),
:deep(.arco-carousel-slide),
:deep(.arco-carousel-item) {
  height: 100%;
}

.product-media__empty {
  display: grid;
  place-items: center;
  height: 100%;
  font-size: 32px;
  color: var(--color-text-3);
}

.product-body {
  padding: 12px;
}

.product-name {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 700;
  white-space: nowrap;
}

.product-desc {
  margin-top: 5px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  line-height: 1.5;
  color: var(--color-text-3);
  white-space: nowrap;
}

.product-meta {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  margin-top: 12px;
}

.money {
  font-weight: 800;
  font-variant-numeric: tabular-nums;
  color: rgb(var(--danger-6));
}

.checkout-panel {
  padding: 14px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

.checkout-panel :deep(.arco-tabs),
.checkout-panel :deep(.arco-tabs-content),
.checkout-panel :deep(.arco-tabs-content-list),
.checkout-panel :deep(.arco-tabs-pane),
.checkout-panel :deep(.arco-spin),
.checkout-panel :deep(.arco-spin-children),
.checkout-panel :deep(.arco-form-item-content),
.checkout-panel :deep(.arco-form-item-content-wrapper),
.checkout-panel :deep(.arco-input-wrapper),
.checkout-panel :deep(.arco-input-outer),
.checkout-panel :deep(.arco-input-number),
.checkout-panel :deep(.arco-textarea-wrapper),
.checkout-panel :deep(.arco-select),
.checkout-panel :deep(.arco-select-view) {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  max-width: 100%;
}

.selected-summary,
.order-card__product {
  display: flex;
  gap: 10px;
  align-items: center;
}

.summary-image {
  flex: 0 0 auto;
  overflow: hidden;
  border-radius: 6px;
}

.summary-text {
  min-width: 0;
}

.order-form {
  margin-top: 14px;
}

.checkout-total {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 0 16px;
  color: var(--color-text-2);
}

.checkout-total strong {
  font-size: 22px;
  color: rgb(var(--danger-6));
}

.order-filter {
  display: grid;
  grid-template-columns: 1fr auto;
  gap: 8px;
  margin-bottom: 12px;
}

.order-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  width: 100%;
  min-width: 0;
  max-height: calc(100vh - 260px);
  padding-right: 2px;
  overflow: auto;
}

.order-card {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  padding: 12px;
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

.order-card__top {
  display: flex;
  gap: 10px;
  justify-content: space-between;
  margin-bottom: 10px;
}

.order-card__top > div {
  min-width: 0;
}

.order-no {
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  font-weight: 700;
  white-space: nowrap;
}

.order-card__name {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.order-card__name span,
.order-card__address,
.logistics-line,
.after-sale-line {
  font-size: 12px;
  color: var(--color-text-3);
}

.order-card__address,
.logistics-line,
.after-sale-line,
.order-card__actions {
  margin-top: 10px;
}

.order-card__address,
.logistics-line,
.after-sale-line {
  overflow-wrap: anywhere;
}

.logistics-line {
  display: flex;
  gap: 6px;
  align-items: center;
  color: rgb(var(--primary-6));
}

@media (width <= 1100px) {
  .physical-shop-page {
    grid-template-columns: 1fr;
    height: auto;
  }

  .checkout-panel {
    overflow: visible;
  }

  .order-list {
    max-height: none;
  }
}

@media (width <= 768px) {
  .physical-shop-page {
    display: flex;
    flex-direction: column;
    gap: 16px;
    padding: 14px;
    background: var(--color-bg-1);
    border: 1px solid var(--color-border-2);
    border-radius: 8px;
  }

  .checkout-panel {
    padding: 0;
    overflow: hidden;
    background: transparent;
    border: 0;
    border-radius: 0;
  }

  .shop-toolbar {
    flex-direction: column;
  }

  .shop-toolbar :deep(.arco-input-wrapper),
  .shop-toolbar :deep(.arco-input-outer),
  .shop-toolbar :deep(.arco-btn) {
    width: 100%;
  }

  .product-grid {
    grid-template-columns: minmax(0, 1fr);
    padding-right: 0;
  }

  .order-list {
    padding-right: 0;
  }
}
</style>
