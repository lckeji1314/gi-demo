<template>
  <GiPageLayout margin>
    <div class="physical-admin-page">
      <a-tabs v-model:active-key="activeTab" v-mobile-tabs type="rounded" class="physical-tabs gi-mobile-tabs">
        <a-tab-pane key="products" title="商品管理">
          <div class="toolbar">
            <a-space wrap>
              <GiButton type="add" @click="openProductModal()"></GiButton>
              <GiButton type="delete" @click="deleteSelectedProducts"></GiButton>
            </a-space>
            <a-space wrap class="toolbar__filters">
              <a-select v-model="productQuery.status" allow-clear placeholder="状态" style="width: 120px">
                <a-option :value="1">上架</a-option>
                <a-option :value="0">下架</a-option>
              </a-select>
              <a-input v-model.trim="productQuery.keyword" allow-clear placeholder="搜索商品名称" style="width: 220px" @press-enter="loadProducts">
                <template #prefix><IconSearch /></template>
              </a-input>
              <GiButton type="search" @click="loadProducts"></GiButton>
              <GiButton type="reset" @click="resetProductQuery"></GiButton>
            </a-space>
          </div>

          <GiTable
            v-model:selected-keys="productSelectedKeys"
            class="gi_table"
            row-key="id"
            :data="products"
            :loading="productLoading"
            :pagination="productPagination"
            :row-selection="{ type: 'checkbox', showCheckedAll: true }"
            :scroll="{ x: 1050 }"
            @refresh="loadProducts"
          >
            <template #columns>
              <a-table-column title="商品" :width="280">
                <template #cell="{ record }">
                  <div class="product-cell">
                    <a-image
                      v-if="record.images?.length"
                      :src="thumbUrl(record.images[0], 128)"
                      :alt="record.name"
                      width="58"
                      height="58"
                      fit="cover"
                      class="product-thumb"
                      :preview-props="{ src: record.images[0] }"
                    />
                    <div v-else class="product-thumb product-thumb--empty">
                      <IconImage />
                    </div>
                    <div class="product-cell__info">
                      <div class="product-name">{{ record.name }}</div>
                      <div class="product-desc">{{ record.description || '暂无说明' }}</div>
                    </div>
                  </div>
                </template>
              </a-table-column>
              <a-table-column title="售价" :width="120" align="right">
                <template #cell="{ record }">
                  <span class="money">¥{{ formatMoney(record.price) }}</span>
                </template>
              </a-table-column>
              <a-table-column title="库存" data-index="stock" :width="90" align="center" />
              <a-table-column title="销量" data-index="sales" :width="90" align="center" />
              <a-table-column title="图片" :width="110" align="center">
                <template #cell="{ record }">
                  <a-tag color="arcoblue">{{ record.images?.length || 0 }} 张</a-tag>
                </template>
              </a-table-column>
              <a-table-column title="状态" :width="90" align="center">
                <template #cell="{ record }">
                  <a-tag :color="record.status === 1 ? 'green' : 'gray'">
                    {{ record.status === 1 ? '上架' : '下架' }}
                  </a-tag>
                </template>
              </a-table-column>
              <a-table-column title="更新时间" data-index="updated_at" :width="180" />
              <a-table-column title="操作" :width="105" align="center" fixed="right">
                <template #cell="{ record }">
                  <a-dropdown trigger="click">
                    <a-button type="primary" size="mini">
                      操作 <IconDown />
                    </a-button>
                    <template #content>
                      <a-doption @click="openProductModal(record)">
                        <IconEdit /> 编辑
                      </a-doption>
                      <a-doption @click="deleteProducts([record.id])">
                        <IconDelete /> 删除
                      </a-doption>
                    </template>
                  </a-dropdown>
                </template>
              </a-table-column>
            </template>
          </GiTable>
        </a-tab-pane>

        <a-tab-pane key="orders" title="订单管理">
          <div class="toolbar toolbar--end">
            <a-space wrap class="toolbar__filters">
              <a-select v-model="orderQuery.status" allow-clear placeholder="订单状态" style="width: 160px">
                <a-option v-for="item in orderStatusOptions" :key="item.value" :value="item.value">{{ item.label }}</a-option>
              </a-select>
              <a-input v-model.trim="orderQuery.keyword" allow-clear placeholder="订单号/商品/收货人/电话" style="width: 260px" @press-enter="loadOrders">
                <template #prefix><IconSearch /></template>
              </a-input>
              <GiButton type="search" @click="loadOrders"></GiButton>
              <GiButton type="reset" @click="resetOrderQuery"></GiButton>
            </a-space>
          </div>

          <GiTable
            class="gi_table"
            row-key="id"
            :data="orders"
            :loading="orderLoading"
            :pagination="orderPagination"
            :scroll="{ x: 1580 }"
            @refresh="loadOrders"
          >
            <template #columns>
              <a-table-column title="订单" :width="260" fixed="left">
                <template #cell="{ record }">
                  <div class="order-main">
                    <a-image v-if="record.product_image" :src="thumbUrl(record.product_image, 128)" :alt="record.product_name" width="52" height="52" fit="cover" class="product-thumb" :preview-props="{ src: record.product_image }" />
                    <div v-else class="product-thumb product-thumb--empty"><IconImage /></div>
                    <div class="order-main__text">
                      <div class="order-no">{{ record.order_no }}</div>
                      <div class="product-name">{{ record.product_name }}</div>
                    </div>
                  </div>
                </template>
              </a-table-column>
              <a-table-column title="UID" data-index="uid" :width="90" align="center" />
              <a-table-column title="数量" data-index="quantity" :width="72" align="center" />
              <a-table-column title="金额" :width="150" align="right">
                <template #cell="{ record }">
                  <div class="amount-stack">
                    <span class="money">¥{{ formatMoney(record.pay_amount) }}</span>
                    <span v-if="record.price_edited" class="amount-note">已改价</span>
                    <span v-else class="amount-note">原价 ¥{{ formatMoney(record.original_amount) }}</span>
                  </div>
                </template>
              </a-table-column>
              <a-table-column title="状态" :width="130" align="center">
                <template #cell="{ record }">
                  <a-tag :color="getOrderStatus(record.status).color">
                    {{ getOrderStatus(record.status).label }}
                  </a-tag>
                </template>
              </a-table-column>
              <a-table-column title="收货信息" :width="260">
                <template #cell="{ record }">
                  <div class="address-cell">
                    <strong>{{ record.consignee }}</strong>
                    <span>{{ record.phone }}</span>
                    <span>{{ record.address }}</span>
                  </div>
                </template>
              </a-table-column>
              <a-table-column title="物流" :width="190">
                <template #cell="{ record }">
                  <div v-if="record.tracking_no" class="address-cell">
                    <strong>{{ record.express_company || '快递' }}</strong>
                    <span>{{ record.tracking_no }}</span>
                  </div>
                  <span v-else class="muted">未发货</span>
                </template>
              </a-table-column>
              <a-table-column title="售后" :width="210">
                <template #cell="{ record }">
                  <div v-if="record.after_sale_status" class="after-sale-cell">
                    <a-tag :color="record.after_sale_status === 'pending' ? 'orange' : record.after_sale_status === 'approved' ? 'green' : 'red'">
                      {{ afterSaleText(record) }}
                    </a-tag>
                    <span>{{ record.after_sale_reason }}</span>
                  </div>
                  <span v-else class="muted">无</span>
                </template>
              </a-table-column>
              <a-table-column title="创建时间" data-index="created_at" :width="170" />
              <a-table-column title="操作" :width="118" align="center" fixed="right">
                <template #cell="{ record }">
                  <a-dropdown trigger="click">
                    <a-button type="primary" size="mini">
                      操作 <IconDown />
                    </a-button>
                    <template #content>
                      <a-doption v-if="record.status === 'pending_pay'" @click="openAdjustModal(record)">
                        <IconEdit /> 改价
                      </a-doption>
                      <a-doption v-if="record.status === 'pending_ship'" @click="openShipModal(record)">
                        <IconSend /> 发货
                      </a-doption>
                      <a-doption v-if="record.after_sale_status === 'pending'" @click="openAfterSaleModal(record)">
                        <IconCheckCircle /> 审核售后
                      </a-doption>
                      <a-doption v-if="canComplete(record.status)" @click="markCompleted(record)">
                        <IconCheck /> 完成
                      </a-doption>
                      <a-doption v-if="canReject(record.status)" @click="rejectOrder(record)">
                        <IconClose /> 驳回
                      </a-doption>
                      <a-doption v-if="canDelete(record.status)" @click="deleteOrder(record)">
                        <IconDelete /> 删除
                      </a-doption>
                    </template>
                  </a-dropdown>
                </template>
              </a-table-column>
            </template>
          </GiTable>
        </a-tab-pane>
      </a-tabs>
    </div>

    <a-modal
      v-model:visible="productModal.visible"
      :title="productModal.form.id ? '编辑实物商品' : '新增实物商品'"
      width="calc(100% - 24px)"
      :modal-style="{ maxWidth: '780px' }"
      :mask-closable="false"
      @before-ok="saveProduct"
      @close="resetProductForm"
    >
      <a-form ref="productFormRef" :model="productModal.form" :rules="productRules" auto-label-width>
        <a-row :gutter="16">
          <a-col :xs="24" :md="16">
            <a-form-item label="商品名称" field="name" required>
              <a-input v-model.trim="productModal.form.name" allow-clear :max-length="120" show-word-limit placeholder="请输入商品名称" />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :md="8">
            <a-form-item label="状态" field="status" required>
              <a-radio-group v-model="productModal.form.status" type="button">
                <a-radio :value="1">上架</a-radio>
                <a-radio :value="0">下架</a-radio>
              </a-radio-group>
            </a-form-item>
          </a-col>
        </a-row>
        <a-row :gutter="16">
          <a-col :xs="24" :md="12">
            <a-form-item label="价格" field="priceNumber" required>
              <a-input-number v-model="productModal.form.priceNumber" :min="0" :precision="2" style="width: 100%">
                <template #prefix>¥</template>
              </a-input-number>
            </a-form-item>
          </a-col>
          <a-col :xs="24" :md="12">
            <a-form-item label="库存" field="stock" required>
              <a-input-number v-model="productModal.form.stock" :min="0" :precision="0" style="width: 100%" />
            </a-form-item>
          </a-col>
        </a-row>
        <a-form-item label="商品图片">
          <a-upload
            accept="image/*"
            multiple
            :show-file-list="false"
            :custom-request="uploadProductImage"
          >
            <a-button type="outline" :loading="productModal.uploading">
              <template #icon><IconUpload /></template>
              上传图片
            </a-button>
          </a-upload>
          <div class="image-list">
            <div v-for="(img, index) in productModal.form.images" :key="img" class="image-item">
              <a-image :src="thumbUrl(img, 128)" alt="商品图片" width="74" height="74" fit="cover" :preview-props="{ src: img }" />
              <a-button size="mini" status="danger" class="image-remove" @click="removeProductImage(index)">
                <IconClose />
              </a-button>
            </div>
          </div>
        </a-form-item>
        <a-form-item label="商品说明" field="description">
          <a-textarea
            v-model.trim="productModal.form.description"
            allow-clear
            :max-length="2000"
            show-word-limit
            :auto-size="{ minRows: 4, maxRows: 8 }"
            placeholder="请输入商品说明、规格、售后说明等"
          />
        </a-form-item>
      </a-form>
    </a-modal>

    <a-modal v-model:visible="adjustModal.visible" title="订单改价" :mask-closable="false" @before-ok="submitAdjustPrice">
      <a-form :model="adjustModal.form" auto-label-width>
        <a-form-item label="订单号">{{ currentOrder?.order_no }}</a-form-item>
        <a-form-item label="当前金额">¥{{ formatMoney(currentOrder?.pay_amount) }}</a-form-item>
        <a-form-item label="新金额" required>
          <a-input-number v-model="adjustModal.form.payAmount" :min="0" :precision="2" style="width: 100%">
            <template #prefix>¥</template>
          </a-input-number>
        </a-form-item>
        <a-form-item label="改价备注">
          <a-textarea v-model.trim="adjustModal.form.adminRemark" :auto-size="{ minRows: 3, maxRows: 5 }" allow-clear />
        </a-form-item>
      </a-form>
    </a-modal>

    <a-modal v-model:visible="shipModal.visible" title="订单发货" :mask-closable="false" @before-ok="submitShip">
      <a-form :model="shipModal.form" auto-label-width>
        <a-form-item label="订单号">{{ currentOrder?.order_no }}</a-form-item>
        <a-form-item label="快递公司">
          <a-input v-model.trim="shipModal.form.expressCompany" allow-clear placeholder="如 顺丰、圆通、中通" />
        </a-form-item>
        <a-form-item label="快递单号" required>
          <a-input v-model.trim="shipModal.form.trackingNo" allow-clear placeholder="请输入快递单号" />
        </a-form-item>
        <a-form-item label="发货备注">
          <a-textarea v-model.trim="shipModal.form.adminRemark" :auto-size="{ minRows: 3, maxRows: 5 }" allow-clear />
        </a-form-item>
      </a-form>
    </a-modal>

    <a-modal v-model:visible="afterSaleModal.visible" title="售后审核" :mask-closable="false" @before-ok="submitAfterSaleAudit">
      <a-form :model="afterSaleModal.form" auto-label-width>
        <a-form-item label="订单号">{{ currentOrder?.order_no }}</a-form-item>
        <a-form-item label="申请类型">{{ currentOrder?.after_sale_type === 'return' ? '退货' : '退款' }}</a-form-item>
        <a-form-item label="申请原因">{{ currentOrder?.after_sale_reason }}</a-form-item>
        <a-form-item label="处理结果" required>
          <a-radio-group v-model="afterSaleModal.form.action" type="button">
            <a-radio value="approve">通过</a-radio>
            <a-radio value="reject">驳回</a-radio>
          </a-radio-group>
        </a-form-item>
        <a-form-item v-if="afterSaleModal.form.action === 'approve'" label="退款金额">
          <a-input-number v-model="afterSaleModal.form.refundAmount" :min="0" :precision="2" style="width: 100%">
            <template #prefix>¥</template>
          </a-input-number>
        </a-form-item>
        <a-form-item label="处理备注">
          <a-textarea v-model.trim="afterSaleModal.form.reply" :auto-size="{ minRows: 3, maxRows: 5 }" allow-clear />
        </a-form-item>
      </a-form>
    </a-modal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { FormInstance, RequestOption, UploadRequest } from '@arco-design/web-vue'
import type { PhysicalOrder, PhysicalOrderStatus, PhysicalProduct, PhysicalProductPayload } from '@/apis/physical-mall'
import { Message, Modal } from '@arco-design/web-vue'
import {
  IconCheck,
  IconCheckCircle,
  IconClose,
  IconDelete,
  IconDown,
  IconEdit,
  IconImage,
  IconSearch,
  IconSend,
  IconUpload
} from '@arco-design/web-vue/es/icon'
import { reactive, ref } from 'vue'
import { adminPhysicalMallAPI, physicalMallStatusMap } from '@/apis/physical-mall'
import { thumbUrl } from '@/utils/thumb'

defineOptions({ name: 'SystemPhysicalMall' })

const activeTab = ref<'products' | 'orders'>('products')
const formatMoney = (value?: string | number) => Number(value || 0).toFixed(2)
const getOrderStatus = (status: PhysicalOrderStatus) => physicalMallStatusMap[status] || { label: status, color: 'gray' }

const productLoading = ref(false)
const products = ref<PhysicalProduct[]>([])
const productSelectedKeys = ref<(string | number)[]>([])
const productQuery = reactive<{ keyword: string, status?: number }>({ keyword: '', status: undefined })
const productPagination = reactive({
  current: 1,
  pageSize: 10,
  total: 0,
  showTotal: true,
  showPageSize: true,
  onChange: (page: number) => {
    productPagination.current = page
    loadProducts()
  },
  onPageSizeChange: (pageSize: number) => {
    productPagination.pageSize = pageSize
    productPagination.current = 1
    loadProducts()
  }
})

const orderLoading = ref(false)
const orders = ref<PhysicalOrder[]>([])
const orderQuery = reactive<{ keyword: string, status?: PhysicalOrderStatus }>({ keyword: '', status: undefined })
const orderPagination = reactive({
  current: 1,
  pageSize: 10,
  total: 0,
  showTotal: true,
  showPageSize: true,
  onChange: (page: number) => {
    orderPagination.current = page
    loadOrders()
  },
  onPageSizeChange: (pageSize: number) => {
    orderPagination.pageSize = pageSize
    orderPagination.current = 1
    loadOrders()
  }
})
const orderStatusOptions = Object.entries(physicalMallStatusMap).map(([value, item]) => ({ value, label: item.label }))

async function loadProducts() {
  productLoading.value = true
  try {
    const res = await adminPhysicalMallAPI.getProducts({
      page: productPagination.current,
      pageSize: productPagination.pageSize,
      keyword: productQuery.keyword || undefined,
      status: productQuery.status
    })
    products.value = res.data.records
    productPagination.total = res.data.total
  } finally {
    productLoading.value = false
  }
}

async function loadOrders() {
  orderLoading.value = true
  try {
    const res = await adminPhysicalMallAPI.getOrders({
      page: orderPagination.current,
      pageSize: orderPagination.pageSize,
      keyword: orderQuery.keyword || undefined,
      status: orderQuery.status
    })
    orders.value = res.data.records
    orderPagination.total = res.data.total
  } finally {
    orderLoading.value = false
  }
}

function resetProductQuery() {
  productQuery.keyword = ''
  productQuery.status = undefined
  productPagination.current = 1
  loadProducts()
}

function resetOrderQuery() {
  orderQuery.keyword = ''
  orderQuery.status = undefined
  orderPagination.current = 1
  loadOrders()
}

const productFormRef = ref<FormInstance>()
const productModal = reactive({
  visible: false,
  uploading: false,
  form: {
    id: 0,
    name: '',
    description: '',
    priceNumber: 0,
    stock: 0,
    status: 1 as 0 | 1,
    images: [] as string[]
  }
})

const productRules = {
  name: [{ required: true, message: '请输入商品名称' }],
  priceNumber: [{ required: true, message: '请输入价格' }],
  stock: [{ required: true, message: '请输入库存' }]
}

function resetProductForm() {
  Object.assign(productModal.form, {
    id: 0,
    name: '',
    description: '',
    priceNumber: 0,
    stock: 0,
    status: 1,
    images: []
  })
  productFormRef.value?.resetFields()
}

function openProductModal(record?: PhysicalProduct) {
  resetProductForm()
  if (record) {
    Object.assign(productModal.form, {
      id: record.id,
      name: record.name,
      description: record.description,
      priceNumber: Number(record.price || 0),
      stock: record.stock,
      status: record.status,
      images: [...(record.images || [])]
    })
  }
  productModal.visible = true
}

async function saveProduct(done: (closed: boolean) => void) {
  if (!productModal.form.name.trim()) {
    Message.warning('请输入商品名称')
    done(false)
    return
  }
  const payload: PhysicalProductPayload = {
    name: productModal.form.name,
    description: productModal.form.description,
    price: formatMoney(productModal.form.priceNumber),
    stock: Math.round(productModal.form.stock),
    status: productModal.form.status,
    images: productModal.form.images
  }
  try {
    if (productModal.form.id) {
      await adminPhysicalMallAPI.updateProduct({ ...payload, id: productModal.form.id })
      Message.success('商品已更新')
    } else {
      await adminPhysicalMallAPI.addProduct(payload)
      Message.success('商品已新增')
    }
    done(true)
    loadProducts()
  } catch {
    done(false)
  }
}

const uploadProductImage = (option: RequestOption): UploadRequest => {
  const { fileItem, onSuccess, onError } = option
  const file = fileItem?.file
  if (!file) {
    onError?.(new Error('未选择文件'))
    return {}
  }
  let aborted = false
  productModal.uploading = true
  void (async () => {
    try {
      const res = await adminPhysicalMallAPI.uploadProductImages([file])
      if (aborted) return
      productModal.form.images.push(...res.data.paths)
      onSuccess?.(res)
      Message.success('图片上传成功')
    } catch (error: any) {
      if (!aborted) onError?.(error)
    } finally {
      if (!aborted) productModal.uploading = false
    }
  })()
  return {
    abort() {
      aborted = true
      productModal.uploading = false
    }
  }
}

function removeProductImage(index: number) {
  productModal.form.images.splice(index, 1)
}

function deleteSelectedProducts() {
  if (!productSelectedKeys.value.length) {
    Message.warning('请选择要删除的商品')
    return
  }
  deleteProducts(productSelectedKeys.value.map((id) => Number(id)))
}

function deleteProducts(ids: number[]) {
  Modal.confirm({
    title: '确认删除',
    content: `确定删除选中的 ${ids.length} 个商品吗？`,
    onOk: async () => {
      await adminPhysicalMallAPI.deleteProducts(ids)
      Message.success('删除成功')
      productSelectedKeys.value = []
      loadProducts()
    }
  })
}

const currentOrder = ref<PhysicalOrder | null>(null)

const adjustModal = reactive({
  visible: false,
  form: { payAmount: 0, adminRemark: '' }
})

function openAdjustModal(order: PhysicalOrder) {
  currentOrder.value = order
  adjustModal.form.payAmount = Number(order.pay_amount || 0)
  adjustModal.form.adminRemark = order.admin_remark || ''
  adjustModal.visible = true
}

async function submitAdjustPrice(done: (closed: boolean) => void) {
  if (!currentOrder.value || adjustModal.form.payAmount <= 0) {
    Message.warning('请输入有效金额')
    done(false)
    return
  }
  try {
    await adminPhysicalMallAPI.adjustPrice({
      order_no: currentOrder.value.order_no,
      pay_amount: formatMoney(adjustModal.form.payAmount),
      admin_remark: adjustModal.form.adminRemark
    })
    Message.success('改价成功')
    done(true)
    loadOrders()
  } catch {
    done(false)
  }
}

const shipModal = reactive({
  visible: false,
  form: { expressCompany: '', trackingNo: '', adminRemark: '' }
})

function openShipModal(order: PhysicalOrder) {
  currentOrder.value = order
  Object.assign(shipModal.form, {
    expressCompany: order.express_company || '',
    trackingNo: order.tracking_no || '',
    adminRemark: order.admin_remark || ''
  })
  shipModal.visible = true
}

async function submitShip(done: (closed: boolean) => void) {
  if (!currentOrder.value || !shipModal.form.trackingNo.trim()) {
    Message.warning('请输入快递单号')
    done(false)
    return
  }
  try {
    await adminPhysicalMallAPI.shipOrder({
      order_no: currentOrder.value.order_no,
      express_company: shipModal.form.expressCompany,
      tracking_no: shipModal.form.trackingNo,
      admin_remark: shipModal.form.adminRemark
    })
    Message.success('发货成功')
    done(true)
    loadOrders()
  } catch {
    done(false)
  }
}

const afterSaleModal = reactive({
  visible: false,
  form: { action: 'approve' as 'approve' | 'reject', refundAmount: 0, reply: '' }
})

function openAfterSaleModal(order: PhysicalOrder) {
  currentOrder.value = order
  afterSaleModal.form.action = 'approve'
  afterSaleModal.form.refundAmount = Number(order.paid_amount || order.pay_amount || 0)
  afterSaleModal.form.reply = ''
  afterSaleModal.visible = true
}

async function submitAfterSaleAudit(done: (closed: boolean) => void) {
  if (!currentOrder.value) {
    done(false)
    return
  }
  try {
    await adminPhysicalMallAPI.auditAfterSale({
      order_no: currentOrder.value.order_no,
      action: afterSaleModal.form.action,
      refund_amount: afterSaleModal.form.action === 'approve' ? formatMoney(afterSaleModal.form.refundAmount) : undefined,
      reply: afterSaleModal.form.reply
    })
    Message.success('售后已处理')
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

function canComplete(status: PhysicalOrderStatus) {
  return status === 'shipped'
}

function canReject(status: PhysicalOrderStatus) {
  return status === 'pending_pay' || status === 'pending_ship'
}

function canDelete(status: PhysicalOrderStatus) {
  return ['pending_pay', 'rejected', 'refunded', 'closed'].includes(status)
}

function markCompleted(order: PhysicalOrder) {
  Modal.confirm({
    title: '确认完成',
    content: `确认将订单 ${order.order_no} 标记为已完成吗？`,
    onOk: async () => {
      await adminPhysicalMallAPI.updateOrderStatus({ order_no: order.order_no, status: 'completed' })
      Message.success('订单已完成')
      loadOrders()
    }
  })
}

function rejectOrder(order: PhysicalOrder) {
  Modal.confirm({
    title: '确认驳回',
    content: order.status === 'pending_ship' ? '该订单已扣费，驳回后会退款到用户余额。' : '确认驳回该待付款订单吗？',
    onOk: async () => {
      await adminPhysicalMallAPI.updateOrderStatus({ order_no: order.order_no, status: 'rejected', admin_remark: '管理员驳回订单' })
      Message.success('订单已驳回')
      loadOrders()
    }
  })
}

function deleteOrder(order: PhysicalOrder) {
  Modal.confirm({
    title: '确认删除',
    content: `确定删除订单 ${order.order_no} 吗？`,
    onOk: async () => {
      await adminPhysicalMallAPI.deleteOrder(order.order_no)
      Message.success('订单已删除')
      loadOrders()
    }
  })
}

loadProducts()
loadOrders()
</script>

<style lang="scss" scoped>
.physical-admin-page {
  min-height: 0;
}

.physical-tabs {
  min-height: 0;
}

.toolbar {
  display: flex;
  gap: 12px;
  justify-content: space-between;
  margin-bottom: 16px;
}

.toolbar--end {
  justify-content: flex-end;
}

.toolbar__filters {
  justify-content: flex-end;
}

.product-cell,
.order-main {
  display: flex;
  gap: 10px;
  align-items: center;
  min-width: 0;
}

.product-thumb {
  flex: 0 0 auto;
  overflow: hidden;
  border-radius: 6px;
}

.product-thumb--empty {
  display: grid;
  place-items: center;
  width: 58px;
  height: 58px;
  color: var(--color-text-3);
  background: var(--color-fill-2);
  border: 1px dashed var(--color-border-2);
}

.product-cell__info,
.order-main__text {
  min-width: 0;
}

.product-name,
.order-no {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 600;
  white-space: nowrap;
}

.product-desc {
  margin-top: 4px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  color: var(--color-text-3);
  white-space: nowrap;
}

.money {
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  color: rgb(var(--danger-6));
}

.amount-stack,
.address-cell,
.after-sale-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.amount-note,
.muted,
.address-cell span,
.after-sale-cell span {
  font-size: 12px;
  color: var(--color-text-3);
}

.image-list {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 12px;
}

.image-item {
  position: relative;
  overflow: hidden;
  border-radius: 6px;
}

.image-remove {
  position: absolute;
  top: 4px;
  right: 4px;
}

@media (width <= 768px) {
  .toolbar {
    flex-direction: column;
  }

  .toolbar__filters,
  :deep(.toolbar__filters .arco-space-item),
  :deep(.toolbar__filters .arco-input-wrapper),
  :deep(.toolbar__filters .arco-select) {
    width: 100% !important;
  }
}
</style>
