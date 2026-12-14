<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <a-select
        v-model="queryParams.title"
        placeholder="输入关键词搜索日志标题"
        allow-clear
        allow-search
        :options="logTitleOptions"
        :field-names="{ label: 'label', value: 'value' }"
        class="gi-filter-item"
        @change="search"
      />
      <a-input
        v-model="queryParams.content"
        placeholder="请输入操作内容"
        allow-clear
        class="gi-filter-item"
        @press-enter="search"
      />
      <a-date-picker
        v-model="queryParams.operationTime"
        :format="isMobile ? 'YYYY-MM-DD' : 'YYYY-MM-DD HH:mm:ss'"
        :show-time="!isMobile"
        :time-picker-props="{ defaultValue: '00:00:00' }"
        :value-format="isMobile ? 'YYYY-MM-DD' : 'YYYY-MM-DD HH:mm:ss'"
        :placeholder="isMobile ? '请选择日期' : '请选择日期时间'"
        class="gi-filter-item"
        allow-clear
      />
      <a-input-number
        v-if="hasPerm('extras:logs:admin')"
        v-model="queryParams.uid"
        placeholder="请输入用户ID"
        :min="1"
        allow-clear
        class="gi-filter-item"
        @press-enter="search"
      />

      <template #operations>
        <a-button type="primary" @click="search">
          <template #icon><icon-search /></template>
          搜索
        </a-button>
        <a-button @click="reset">
          <template #icon><icon-refresh /></template>
          重置
        </a-button>
      </template>
    </GiFilterBar>

    <GiTable
      class="gi_table"
      row-key="id"
      :data="tableData"
      :pagination="pagination"
      :loading="loading"
      :scroll="tableScroll" :virtual-list-props="virtualProps"
      @refresh="search"
    >
      <template #columns>
        <a-table-column v-if="hasPerm('extras:logs:admin')" title="用户ID" data-index="uid" :width="100" align="center" />
        <a-table-column title="日志标题" data-index="title" :width="150" />
        <a-table-column title="操作内容" data-index="content" />
        <a-table-column title="消耗金额" data-index="consume_amount" :width="120">
          <template #cell="{ record }">
            <span :class="{ 'text-danger': Number(record.consume_amount) < 0 }">
              {{ typeof record.consume_amount === 'number' ? record.consume_amount.toFixed(2) : record.consume_amount ?? '0.00' }}
            </span>
          </template>
        </a-table-column>
        <a-table-column title="剩余金额" data-index="remaining_amount" :width="120">
          <template #cell="{ record }">
            {{ typeof record.remaining_amount === 'number' ? record.remaining_amount.toFixed(2) : record.remaining_amount ?? '0.00' }}
          </template>
        </a-table-column>
        <a-table-column title="操作时间" data-index="operation_time" :width="180" align="center" />
      </template>
    </GiTable>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { SystemLogParams } from '@/apis/extras'
import { getSystemLogs } from '@/apis/extras'
import { useBreakpoint, useTable, useTableVirtual } from '@/hooks'
import { hasPerm } from '@/utils/has'

defineOptions({ name: 'ExtrasLogs' })

const { tableScroll, virtualProps } = useTableVirtual(1000)

const { breakpoint } = useBreakpoint()
const isMobile = computed(() => ['xs', 'sm'].includes(breakpoint.value))

/** 与 Go 后端写入 lc_study_logs 的标题保持一致，包含动态标题和事务写入。 */
const logTitleOptions = [
  { label: '登录成功', value: '登录成功' },
  { label: '登录失败', value: '登录失败' },
  { label: '找回密码', value: '找回密码' },
  { label: '订单补刷', value: '订单补刷' },
  { label: '订单暂停', value: '订单暂停' },
  { label: '修改密码', value: '修改密码' },
  { label: '查课', value: '查课' },
  { label: '添加任务', value: '添加任务' },
  { label: '匹配下单', value: '匹配下单' },
  { label: 'API下单', value: 'API下单' },
  { label: 'API补刷', value: 'API补刷' },
  { label: 'API暂停', value: 'API暂停' },
  { label: 'API改密', value: 'API改密' },
  { label: '用户注册', value: '用户注册' },
  { label: '邀请码注册用户', value: '邀请码注册用户' },
  { label: '账号修改', value: '账号修改' },
  { label: '后台开户-开通者', value: '后台开户-开通者' },
  { label: '后台开户-被开通者', value: '后台开户-被开通者' },
  { label: '加款', value: '加款' },
  { label: '跨户加款', value: '跨户加款' },
  { label: '修改等级', value: '修改等级' },
  { label: '泰山下单成功', value: '泰山下单成功' },
  { label: '泰山删除订单', value: '泰山删除订单' },
  { label: '泰山xyb绑微成功', value: '泰山xyb绑微成功' },
  { label: '泰山立即打卡', value: '泰山立即打卡' },
  { label: '泰山编辑订单', value: '泰山编辑订单' },
  { label: '泰山批量删除订单', value: '泰山批量删除订单' },
  { label: 'API泰山下单成功', value: 'API泰山下单成功' },
  { label: 'API泰山删除订单', value: 'API泰山删除订单' },
  { label: 'API泰山xyb绑微成功', value: 'API泰山xyb绑微成功' },
  { label: 'API泰山立即打卡', value: 'API泰山立即打卡' },
  { label: 'API泰山编辑订单', value: 'API泰山编辑订单' },
  { label: 'API泰山批量删除订单', value: 'API泰山批量删除订单' },
  { label: '订单审核', value: '订单审核' },
  { label: '订单退款', value: '订单退款' },
  { label: '雷电运动下单', value: '雷电运动下单' },
  { label: '雷电退款', value: '雷电退款' },
  { label: '闪电运动下单', value: '闪电运动下单' },
  { label: '闪电运动退款', value: '闪电运动退款' },
  { label: '星途下单预扣', value: '星途下单预扣' },
  { label: '星途下单退回', value: '星途下单退回' },
  { label: '星途追加预扣', value: '星途追加预扣' },
  { label: '星途追加退回', value: '星途追加退回' },
  { label: '星途删除退款', value: '星途删除退款' },
  { label: '星途开通预扣', value: '星途开通预扣' },
  { label: '星途开通退回', value: '星途开通退回' },
  { label: '破界下单预扣', value: '破界下单预扣' },
  { label: '破界下单退回', value: '破界下单退回' },
  { label: '破界退款', value: '破界退款' },
  { label: '顾客下单', value: '顾客下单' },
  { label: '发货拦截', value: '发货拦截' },
  { label: '杀手运动下单', value: '杀手运动下单' },
  { label: '杀手运动退款', value: '杀手运动退款' },
  { label: '杀手运动补扣待处理', value: '杀手运动补扣待处理' },
  { label: 'API杀手运动下单', value: 'API杀手运动下单' },
  { label: 'API杀手运动退款', value: 'API杀手运动退款' },
  { label: '鲸鱼乐跑下单', value: '鲸鱼乐跑下单' },
  { label: '鲸鱼乐跑退款', value: '鲸鱼乐跑退款' },
  { label: '鲸鱼KEEP下单', value: '鲸鱼KEEP下单' },
  { label: '鲸鱼KEEP退款', value: '鲸鱼KEEP退款' },
  { label: '鲸鱼宥马下单', value: '鲸鱼宥马下单' },
  { label: '鲸鱼宥马退款', value: '鲸鱼宥马退款' },
  { label: '鲸鱼云运动下单', value: '鲸鱼云运动下单' },
  { label: '鲸鱼云运动退款', value: '鲸鱼云运动退款' },
  { label: '鲸鱼咕咚下单', value: '鲸鱼咕咚下单' },
  { label: '鲸鱼咕咚退款', value: '鲸鱼咕咚退款' },
  { label: '鲸鱼悦跑下单', value: '鲸鱼悦跑下单' },
  { label: '鲸鱼悦跑退款', value: '鲸鱼悦跑退款' },
  { label: '鲸鱼小步点下单', value: '鲸鱼小步点下单' },
  { label: '鲸鱼小步点退款', value: '鲸鱼小步点退款' },
  { label: '鲸鱼闪动校园下单', value: '鲸鱼闪动校园下单' },
  { label: '鲸鱼闪动校园退款', value: '鲸鱼闪动校园退款' },
  { label: '鲸鱼运动世界校园下单', value: '鲸鱼运动世界校园下单' },
  { label: '鲸鱼运动世界校园退款', value: '鲸鱼运动世界校园退款' },
  { label: '商城查课', value: '商城查课' },
  { label: '商城下单', value: '商城下单' },
  { label: '商城补单', value: '商城补单' },
  { label: '实物商城下单', value: '实物商城下单' },
  { label: '实物商城支付', value: '实物商城支付' },
  { label: '实物订单驳回退款', value: '实物订单驳回退款' },
  { label: '实物商城售后退款', value: '实物商城售后退款' },
  { label: '用户质押开通', value: '用户质押开通' },
  { label: '密价直接购买', value: '密价直接购买' },
  { label: '密价自动延期', value: '密价自动延期' },
  { label: '密价自动终止', value: '密价自动终止' },
  { label: '在线充值', value: '在线充值' },
  { label: '在线充值扣款', value: '在线充值扣款' },
  { label: '扣款', value: '扣款' }
]

const queryParams = reactive({
  title: '',
  content: '',
  uid: undefined as number | undefined,
  operationTime: ''
})

// 使用 useTable hook
const { loading, tableData, pagination, search } = useTable(
  (p) => {
    const params: SystemLogParams = {
      ...queryParams,
      ...p
    }
    // 移除空字符串和 undefined 参数
    if (!params.uid) delete params.uid
    if (!params.operationTime) delete params.operationTime
    return getSystemLogs(params)
  },
  { immediate: true, rowKey: 'id' }
)

// 重置
const reset = () => {
  queryParams.title = ''
  queryParams.content = ''
  queryParams.uid = undefined
  queryParams.operationTime = ''
  search()
}
</script>

<style lang="scss" scoped>
.text-danger {
  color: rgb(var(--red-6));
}
</style>
