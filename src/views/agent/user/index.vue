<template>
<GiPageLayout margin>
<GiFilterBar>
      <template #actions>
        <GiButton type="add" @click="onAdd"></GiButton>
        <GiButton v-if="hasKuahuPerm" type="primary" @click="onOpenKuahu">
          <IconSafe /> 跨户充值
        </GiButton>
      </template>

      <a-input-group class="gi-filter-item search-input-group">
        <a-select v-model="queryParams.searchType" :options="searchTypeOptions" style="width: 100px;"></a-select>
        <a-input v-model="queryParams.searchValue" placeholder="请输入搜索内容" allow-clear @press-enter="doSearch"></a-input>
      </a-input-group>

      <template #operations>
        <a-button v-throttle-click type="primary" @click="doSearch">搜索</a-button>
        <a-button v-throttle-click @click="resetSearch">重置</a-button>
      </template>
    </GiFilterBar>

    <GiTable class="gi_table" row-key="id" :loading="loading" :data="userList"
      :scroll="tableScroll" :virtual-list-props="virtualProps" :pagination="pagination" @refresh="search">
      <template #columns>
        <a-table-column title="UID" :width="50" align="center">
          <template #cell="{ record }">
            <div>{{ record.id }}</div>
          </template>
        </a-table-column>
        <a-table-column title="昵称" :width="50">
          <template #cell="{ record }">
            <GiCellAvatar :avatar="record.avatar" :name="record.nickname"></GiCellAvatar>
          </template>
        </a-table-column>
        <a-table-column title="账号" data-index="username" :width="60" align="center">
          <template #cell="{ record }">
            <span>{{ record.username }}</span>
          </template>
        </a-table-column>
        <a-table-column title="余额" :width="40" align="center">
          <template #cell="{ record }">
            {{ record.balance ?? '-' }}
          </template>
        </a-table-column>
        <a-table-column title="等级" :width="40" align="center">
          <template #cell="{ record }">
            <span>{{ record.level || '-' }}</span>
          </template>
        </a-table-column>
        <a-table-column title="订单" :width="40" align="center">
          <template #cell="{ record }">
            <span>{{ record.orderCount ?? '-' }}</span>
          </template>
        </a-table-column>
        <a-table-column v-if="canManageUser" title="上级UID" :width="50" align="center">
          <template #cell="{ record }">
            <div>{{ record.parentUid || '-' }}</div>
          </template>
        </a-table-column>
        <a-table-column title="操作" :width="30" align="center" :fixed="fixed">
          <template #cell="{ record }">
            <a-dropdown v-if="canManageUser" trigger="click">
              <a-button v-throttle-click type="primary" size="mini">
                操作 <IconDown />
              </a-button>
              <template #content>
                <a-doption v-throttle-click @click="onEdit(record.id)">
                  <IconEdit /> 编辑
                </a-doption>
                <a-doption v-throttle-click :disabled="record.disabled" @click="onDelete(record)">
                  <IconDelete /> 删除
                </a-doption>
              </template>
            </a-dropdown>
            <a-dropdown v-else trigger="click">
              <a-button v-throttle-click type="primary" size="mini">
                操作 <IconDown />
              </a-button>
              <template #content>
                <a-doption v-throttle-click @click="onRecharge(record)">
                  <IconPlus /> 充值
                </a-doption>
                <a-doption v-throttle-click @click="onUpgrade(record)">
                  <IconArrowRise /> 升级
                </a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </GiTable>

    <!-- 代理余额充值弹窗 -->
    <a-modal
      v-model:visible="rechargeVisible"
      title="余额充值"
      width="calc(100% - 20px)"
      :modal-style="{ maxWidth: '480px' }"
      :body-style="{ paddingBottom: '8px' }"
      :mask-closable="false"
      :ok-loading="loading"
      @before-ok="submitRecharge"
    >
      <a-form layout="vertical" size="small" :model="{}">
        <a-form-item label="充值金额" required>
          <a-input-number
            v-model="rechargeAmount"
            :min="0"
            :precision="2"
            placeholder="请输入充值金额"
            style="width: 100%"
            :hide-button="true"
          >
            <template #prefix>¥</template>
          </a-input-number>
        </a-form-item>
        <a-typography-paragraph type="secondary">
          实际扣费 = 当前用户等级 / 下级用户等级 × 充值金额，具体金额由系统自动计算。
        </a-typography-paragraph>
      </a-form>
    </a-modal>

    <!-- 代理升级弹窗 -->
    <a-modal
      v-model:visible="upgradeVisible"
      title="升级等级"
      width="calc(100% - 20px)"
      :modal-style="{ maxWidth: '480px' }"
      :body-style="{ paddingBottom: '8px' }"
      :mask-closable="false"
      :ok-loading="loading"
      @before-ok="submitUpgrade"
    >
      <a-form layout="vertical" size="small" :model="{}">
        <a-form-item label="升级到等级" required>
          <a-select
            v-model="upgradeGradeId"
            :options="gradeOptions"
            :loading="loadingGradeOptions"
            placeholder="请选择升级到的等级"
            allow-clear
          />
        </a-form-item>
        <a-typography-paragraph type="secondary">
          仅支持向上升级等级，不能降低当前等级。
        </a-typography-paragraph>
      </a-form>
    </a-modal>

    <!-- 跨户充值弹窗（顶部按钮：输入 UID；行内操作：直接显示目标用户） -->
    <a-modal
      v-model:visible="kuahuVisible"
      title="跨户充值"
      width="calc(100% - 20px)"
      :modal-style="{ maxWidth: '480px' }"
      :body-style="{ paddingBottom: '8px' }"
      :mask-closable="false"
      :ok-loading="loading"
      @before-ok="submitKuahu"
    >
      <a-form layout="vertical" size="small" :model="{}">
        <template v-if="currentUserInfo.id">
          <a-form-item label="目标用户">
            <a-input :model-value="`UID: ${currentUserInfo.id}（${currentUserInfo.username || '-'}/${currentUserInfo.nickname || '-'}）`" readonly />
          </a-form-item>
        </template>
        <template v-else>
          <a-form-item label="目标用户UID" required>
            <a-input-number
              v-model="kuahuTopUid"
              :min="1"
              placeholder="请输入目标用户UID"
              style="width: 100%"
              :hide-button="true"
            />
          </a-form-item>
        </template>
        <a-form-item label="充值金额" required>
          <a-input-number
            v-model="kuahuAmount"
            :min="0"
            :precision="2"
            placeholder="请输入充值金额"
            style="width: 100%"
            :hide-button="true"
          >
            <template #prefix>¥</template>
          </a-input-number>
        </a-form-item>
        <a-typography-paragraph type="danger">
          充错不退！实际扣费 = 当前用户等级 / 目标用户等级 × 充值金额。
        </a-typography-paragraph>
      </a-form>
    </a-modal>

    <AddUserModal ref="AddUserModalRef" @save-success="search"></AddUserModal>
    <AdminUserModal v-if="canManageUser" ref="AdminUserModalRef" @save-success="search" />
  </GiPageLayout>
</template>

<script setup lang="ts">
import type * as T from '@/apis/system/user'
import { Message, Modal } from '@arco-design/web-vue'
import { IconArrowRise, IconDelete, IconDown, IconEdit, IconPlus, IconSafe } from '@arco-design/web-vue/es/icon'

import { getLis as getGradeList } from '@/apis/system/grade'
import { baseAPI, kuahuCheck, kuahuRecharge as kuahuRechargeAPI, recharge as rechargeAPI, upgrade as upgradeAPI } from '@/apis/system/user'
import { useTable, useTableVirtual } from '@/hooks'
import { hasPerm } from '@/utils/has'
import AddUserModal from './AddUserModal.vue'
import AdminUserModal from './AdminUserModal.vue'

defineOptions({ name: 'AgentUser' })

const { tableScroll, virtualProps } = useTableVirtual(1700)

type UserRecord = T.ListItem & {
  orderCount?: number
  money?: number
  level?: number | string
}

// 搜索类型选项（基础配置）
const baseSearchTypeOptions = [
  { label: 'UID', value: 'uid' },
  { label: '上级UID', value: 'parentUid' },
  { label: '账号', value: 'username' },
  { label: '昵称', value: 'nickname' }
]

// 权限判断：编辑删除按钮仅管理员可见
const canManageUser = computed(() => hasPerm('agent:user:admin'))

// 根据权限动态控制「上级UID」筛选项是否可见
const searchTypeOptions = computed(() => {
  if (canManageUser.value) {
    return baseSearchTypeOptions
  }
  return baseSearchTypeOptions.filter((item) => item.value !== 'parentUid')
})
const AddUserModalRef = useTemplateRef('AddUserModalRef')
const AdminUserModalRef = useTemplateRef('AdminUserModalRef')

// 跨户充值权限
const hasKuahuPerm = ref(false)
const checkKuahuPerm = async () => {
  try {
    const res: any = await kuahuCheck()
    hasKuahuPerm.value = res.data === true
  } catch {
    hasKuahuPerm.value = false
  }
}
checkKuahuPerm()

// 充值 & 升级相关状态
const rechargeVisible = ref(false)
const kuahuVisible = ref(false)
const kuahuTopUid = ref<number | undefined>(undefined)
const upgradeVisible = ref(false)
const currentUser = ref<UserRecord | null>(null)
const rechargeAmount = ref<number | undefined>(undefined)
const kuahuAmount = ref<number | undefined>(undefined)

const upgradeGradeId = ref<number | undefined>(undefined)
const gradeOptions = ref<{ label: string, value: number }[]>([])
const loadingGradeOptions = ref(false)

const currentUserInfo = computed<UserRecord>(() => {
  return (currentUser.value || {}) as UserRecord
})

// 筛选条件
const queryParams = reactive({
  searchType: 'uid',
  searchValue: ''
})

const {
  loading,
  tableData: userList,
  pagination,
  search,
  fixed,
  handleDelete
} = useTable((page) => {
  const payload: any = { ...page }
  if (queryParams.searchValue) {
    payload[queryParams.searchType] = queryParams.searchValue
  }
  return baseAPI.getList(payload)
}, { immediate: true })

const doSearch = () => {
  search()
}

const resetSearch = () => {
  queryParams.searchValue = ''
  search()
}

const onAdd = () => {
  AddUserModalRef.value?.add()
}

const onEdit = (uid: number) => {
  AdminUserModalRef.value?.edit(uid)
}

const onDelete = (item: T.ListItem) => {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除用户「${item.nickname || item.username}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      const singleId: any = Number.isNaN(Number(item.id)) ? item.id : Number(item.id)
      await handleDelete(() => baseAPI.delete({ ids: [singleId] as any }), { showModal: false })
    }
  })
}

const onRecharge = (item: UserRecord) => {
  currentUser.value = item
  rechargeAmount.value = undefined
  rechargeVisible.value = true
}

const onOpenKuahu = () => {
  currentUser.value = null
  kuahuTopUid.value = undefined
  kuahuAmount.value = undefined
  kuahuVisible.value = true
}

const submitRecharge = async () => {
  if (!currentUserInfo.value.id) {
    return false
  }
  const amt = Number(rechargeAmount.value)
  if (Number.isNaN(amt) || amt <= 0) {
    Message.error('请输入有效的充值金额（大于0）')
    return false
  }
  const payload = {
    uid: currentUserInfo.value.id,
    amount: String(Math.round(amt * 100) / 100)
  }
  try {
    await rechargeAPI(payload)
    Message.success('充值成功')
    rechargeVisible.value = false
    await search()
    return true
  } catch {
    // 错误提示已由全局拦截器处理
    return false
  }
}

const submitKuahu = async () => {
  const targetUid = currentUserInfo.value?.id || kuahuTopUid.value
  if (!targetUid) {
    Message.error('请指定目标用户UID')
    return false
  }
  const amt = Number(kuahuAmount.value)
  if (Number.isNaN(amt) || amt <= 0) {
    Message.error('请输入有效的充值金额（大于0）')
    return false
  }
  const payload = {
    uid: targetUid,
    amount: String(Math.round(amt * 100) / 100)
  }
  try {
    await kuahuRechargeAPI(payload)
    Message.success('跨户充值成功')
    kuahuVisible.value = false
    await search()
    return true
  } catch {
    return false
  }
}

const fetchGradeOptions = async () => {
  if (gradeOptions.value.length) {
    return
  }
  loadingGradeOptions.value = true
  try {
    const res: any = await getGradeList()
    const records: any[] = Array.isArray(res?.data?.records)
      ? res.data.records
      : Array.isArray(res?.data?.list)
        ? res.data.list
        : Array.isArray(res?.data)
          ? res.data
          : []
    gradeOptions.value = records.map((item: any) => {
      const level = Number(item.addprice)
      const money = Number(item.money ?? 0)
      const moneyText = Number.isNaN(money) ? '' : ` 扣${money.toFixed(2)}`
      const id = Number(item.id ?? item.ID)
      return {
        label: `${item.name}  ${level}${moneyText}`,
        value: Number.isNaN(id) ? level : id
      }
    })
  } catch {
    gradeOptions.value = []
  } finally {
    loadingGradeOptions.value = false
  }
}

const onUpgrade = async (item: UserRecord) => {
  currentUser.value = item
  upgradeGradeId.value = undefined
  await fetchGradeOptions()
  upgradeVisible.value = true
}

const submitUpgrade = async () => {
  if (!currentUserInfo.value.id) {
    return false
  }
  const gid = Number(upgradeGradeId.value)
  if (Number.isNaN(gid) || gid <= 0) {
    Message.error('请选择要升级到的等级')
    return false
  }
  const payload = {
    uid: currentUserInfo.value.id,
    gradeId: gid
  }
  try {
    await upgradeAPI(payload)
    Message.success('升级成功')
    upgradeVisible.value = false
    await search()
    return true
  } catch {
    return false
  }
}
</script>

<style lang="scss" scoped>
/* 操作栏/筛选栏布局与响应式已收敛到 GiFilterBar 组件，此处仅保留本页特有样式 */
</style>
