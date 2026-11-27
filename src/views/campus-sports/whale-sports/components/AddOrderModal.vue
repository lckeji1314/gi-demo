<template>
  <a-modal
    v-model:visible="visible"
    :title="isEdit ? '编辑订单' : '新增订单'"
    :width="isMobileModal ? '100%' : '720px'"
    :style="isMobileModal ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobileModal ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :mask-closable="false"
    :loading="editInfoLoading"
    @cancel="handleClose"
  >
    <div v-if="isEdit" class="modal-top-meta">
      当前跑步次数剩余 {{ editRefuncCnt }} 次
    </div>
    <a-form
      :model="addForm"
      :layout="isMobileModal ? 'vertical' : 'horizontal'"
      auto-label-width
    >
      <!-- 平台选择 / 显示 -->
      <a-form-item v-if="!isEdit" label="选择平台" required>
        <a-select v-model="addForm.platform" placeholder="请选择平台" class="full-width" @change="handlePlatformChange">
          <a-option v-for="item in whaleList" :key="item.code" :value="item.code">
            <SportsOptionLabel :name="item.name" :price="item.basePrice || 0" :unit="item.calcType === 'KM' ? '公里' : '次'" />
          </a-option>
        </a-select>
      </a-form-item>

      <a-form-item v-if="isEdit" label="平台">
        <a-tag :color="getPlatformColor(addForm.platform)">{{ getPlatformName(addForm.platform) }}</a-tag>
      </a-form-item>

      <a-divider />

      <!-- 编辑模式：只读信息 -->
      <template v-if="isEdit">
        <a-form-item label="用户账号">
          <a-input :model-value="addForm.user_account || addForm.phone" disabled class="full-width" />
        </a-form-item>
        <a-form-item v-if="addForm.pass || addForm.password || currentNeedPassword" label="用户密码">
          <a-input :model-value="addForm.password || addForm.pass" disabled class="full-width" />
        </a-form-item>
        <a-form-item v-if="addForm.platform === 'yyd'" label="学校">
          <a-input :model-value="addForm.school_name || addForm.school_id" disabled class="full-width" />
        </a-form-item>
        <a-form-item v-if="showStudentActionRow" label="学生操作">
          <div class="inline-control-row">
            <a-popconfirm
              v-if="showRunRuleAction"
              content="确认当前规则有误，对规则进行更新同步？请勿频繁重复提交更新。"
              @ok="handleUpdateRunRuleConfirm"
            >
              <a-button type="text" size="small" class="help-trigger">
                规则有误？
              </a-button>
            </a-popconfirm>
            <a-popconfirm
              v-if="showCheckRecordAction"
              content="源台限制七天内只能检查一次，确认提交检查吗？"
              :ok-loading="checkRecordLoading"
              @ok="handleCheckRecordList"
            >
              <a-button type="text" size="small" class="help-trigger" :loading="checkRecordLoading">
                跑步被清？
              </a-button>
            </a-popconfirm>
          </div>
        </a-form-item>
      </template>

      <!-- 新增模式：账号/学校/查询 -->
      <template v-if="!isEdit">
        <div v-if="addForm.platform === 'bdlp'" class="modal-help-row">
          <a-tooltip
            position="top"
            :trigger="['hover', 'click']"
            content="可以补跑当天内的记录，可能需要下单后自行修改日期时间"
          >
            <a-button type="text" size="small" class="help-trigger">
              <template #icon><IconInfoCircle /></template>
              补跑说明
            </a-button>
          </a-tooltip>
        </div>

        <a-form-item v-if="addForm.platform === 'yyd'" label="搜索学校" required>
          <a-select
            v-model="addForm.school_id" allow-search placeholder="搜索并选择学校"
            :filter-option="false" :allow-clear="true" :remote-filter="true"
            :loading="schoolLoading" :disabled="lookupLocked" class="full-width" @search="handleSchoolSearch"
          >
            <a-option v-for="item in schoolOptions" :key="item.school_id" :value="item.school_id" :label="item.name" />
          </a-select>
        </a-form-item>

        <a-form-item v-if="addForm.platform === 'bdlp' && !isEdit" label="今日校园">
          <div class="inline-control-row">
            <a-switch v-model="addForm.is_jrxy" :checked-value="1" :unchecked-value="0" />
            <a-tooltip
              position="top"
              :trigger="['hover', 'click']"
              content="今日校园学生首次查询需要勾选，后续查询无需再勾选"
            >
              <a-button type="text" size="small" class="help-trigger">
                <template #icon><IconInfoCircle /></template>
                查询说明
              </a-button>
            </a-tooltip>
          </div>
        </a-form-item>

        <a-form-item v-if="addForm.platform === 'bdlp' && !isEdit && !userInfo && addForm.is_jrxy === 1" label="学校名称" required>
          <a-input v-model="addForm.jrxy_school_name" placeholder="请输入学校名称" class="full-width" />
        </a-form-item>

        <a-form-item label="用户账号" required>
          <div style="display: flex; flex-direction: column; gap: 6px; width: 100%;">
            <a-input-group style=" display: flex;width: 100%;">
              <a-input
                v-model="addForm.phone"
                :placeholder="addForm.platform === 'bdlp' ? '请输入UID' : (addForm.platform === 'ydsjxy' ? '请输入运动世界账号' : '请输入账号/手机号')"
                :disabled="lookupLocked"
                style="flex: 1;"
              />
              <a-button type="primary" :loading="queryLoading" :disabled="lookupLocked" @click="handleGetUserInfo">
                {{ (addForm.platform === 'keep' && keepUseCaptcha) || (addForm.platform === 'ymty' && ymtyCaptchaVisible) ? '验证码登录' : '点击查询' }}
              </a-button>
              <a-button @click="handleResetLookup">重置</a-button>
            </a-input-group>
            <div v-if="addForm.platform === 'keep' && !userInfo" class="keep-login-extra">
              <a-button
                type="text"
                size="small"
                class="keep-login-toggle"
                @click="toggleKeepCaptchaLogin"
              >
                {{ keepUseCaptcha ? '使用密码登录' : '使用验证码登录' }}
              </a-button>
              <div v-if="keepUseCaptcha" class="keep-captcha-row">
                <a-input
                  v-model="addForm.code"
                  placeholder="请输入验证码"
                  allow-clear
                  class="keep-captcha-input"
                />
                <a-button
                  :loading="keepCaptchaLoading"
                  :disabled="keepCaptchaSec > 0"
                  @click="sendKeepCaptcha"
                >
                  {{ keepCaptchaSec > 0 ? `${keepCaptchaSec}秒后获取` : '获取验证码' }}
                </a-button>
              </div>
            </div>
            <div v-if="addForm.platform === 'ymty' && ymtyCaptchaVisible && !userInfo" class="ymty-captcha-row">
              <a-input
                v-model="addForm.pic_code"
                placeholder="请输入图形验证码"
                allow-clear
                class="ymty-captcha-input"
              />
              <button
                type="button"
                class="ymty-captcha-image"
                :disabled="ymtyCaptchaLoading"
                @click="fetchYmtyCaptcha"
              >
                <img v-if="ymtyCaptchaImage" :src="ymtyCaptchaImage" alt="验证码" />
                <span v-else>{{ ymtyCaptchaLoading ? '加载中' : '刷新' }}</span>
              </button>
              <a-button size="small" :loading="ymtyCaptchaLoading" @click="fetchYmtyCaptcha">
                刷新
              </a-button>
            </div>
            <div v-if="addForm.platform === 'ydsjxy' && ydsjxyGtParams && !userInfo" class="ydsjxy-geetest-wrap">
              <GeetestChallenge :key="addForm.gt_valid_uuid" :params="ydsjxyGtParams" @success="handleYdsjxyGeetestSuccess" />
              <a-button size="small" :loading="ydsjxyGtLoading" @click="prepareYdsjxyGeetest">刷新验证</a-button>
            </div>
            <div v-if="showStudentActionRow" class="student-action-inline">
              <a-popconfirm
                v-if="showRunRuleAction"
                content="确认当前规则有误，对规则进行更新同步？请勿频繁重复提交更新。"
                @ok="handleUpdateRunRuleConfirm"
              >
                <a-button type="text" size="small" class="help-trigger">规则有误？</a-button>
              </a-popconfirm>
              <a-popconfirm
                v-if="showCheckRecordAction"
                content="源台限制七天内只能检查一次，确认提交检查吗？"
                :ok-loading="checkRecordLoading"
                @ok="handleCheckRecordList"
              >
                <a-button type="text" size="small" class="help-trigger" :loading="checkRecordLoading">跑步被清？</a-button>
              </a-popconfirm>
            </div>
          </div>
        </a-form-item>

        <a-form-item
          v-if="addForm.platform !== 'bdlp' && (currentNeedPassword || ['sdxy', 'ydsjxy'].includes(addForm.platform)) && !(addForm.platform === 'keep' && keepUseCaptcha)"
          label="用户密码"
        >
          <a-input-password v-model="addForm.password" placeholder="下过单可不填密码" :disabled="lookupLocked" class="full-width" allow-clear />
        </a-form-item>
      </template>

      <!-- 查询成功后 / 编辑模式：运行参数 -->
      <template v-if="userInfo || isEdit">
        <a-form-item v-if="addForm.platform === 'bdlp' && (userInfo || isEdit)" label="学生状态">
          <div class="bdlp-student-status">
            <a-tag v-if="addForm.school_name" color="arcoblue">{{ addForm.school_name }}</a-tag>
            <a-tag :color="addForm.is_auth === 1 ? 'green' : 'red'">
              {{ bdlpAuthText }}
            </a-tag>
            <a-tag v-if="bdlpDeviceText" color="purple">{{ bdlpDeviceText }}</a-tag>
          </div>
        </a-form-item>

        <a-form-item v-if="['sdxy', 'ydsjxy'].includes(addForm.platform)" label="学生信息">
          <div class="bdlp-student-status">
            <a-tag v-if="addForm.platform === 'ydsjxy' && (addForm.zone_name || addForm.school_name)" color="arcoblue">
              {{ addForm.zone_name || addForm.school_name }}
            </a-tag>
            <a-tag v-else-if="addForm.platform === 'sdxy' && addForm.school_name" color="arcoblue">
              {{ addForm.school_name }}
            </a-tag>
            <a-tag v-if="addForm.platform === 'sdxy' && userInfo?.is_ban" color="red">已封禁</a-tag>
            <a-tag v-if="addForm.platform === 'sdxy' && addForm.is_term_out === 1" color="orange">学期已结束</a-tag>
          </div>
        </a-form-item>

        <a-form-item v-if="addForm.platform === 'ymty'" label="是否补跑">
          <a-switch
            v-model="addForm.repair"
            :checked-value="1"
            :unchecked-value="0"
            :disabled="isEdit"
            @change="handleYmtyRepairChangeLocal"
          />
          <span style="margin-left: 12px; font-size: 13px; color: var(--color-text-3);">补跑 1.5 倍扣费</span>
        </a-form-item>

        <a-form-item v-if="addForm.platform === 'xbd'" label="是否补跑">
          <a-switch
            v-model="addForm.repair"
            :checked-value="1"
            :unchecked-value="0"
            :disabled="isEdit"
            @change="handleXbdRepairChangeLocal"
          />
          <span style="margin-left: 12px; font-size: 13px; color: var(--color-text-3);">补跑 2 倍扣费</span>
        </a-form-item>

        <a-form-item v-if="addForm.platform === 'ydsjxy'" label="是否补跑">
          <a-switch
            v-model="addForm.repair"
            :checked-value="1"
            :unchecked-value="0"
            :disabled="isEdit"
            @change="handleYdsjxyRepairChangeLocal"
          />
          <span style="margin-left: 12px; font-size: 13px; color: var(--color-text-3);">补跑 5 倍扣费，可从三天前开始分配</span>
        </a-form-item>

        <a-form-item label="跑步类型" :required="!isEdit">
          <div class="inline-control-row">
              <a-radio-group
              v-model="addForm.run_type" type="button" :disabled="isEdit || (addForm.platform === 'ydsjxy' ? !userInfo : !addForm.student_id)"
              style="flex-wrap: wrap;"
              @change="handleRunTypeChangeLocal"
            >
              <template v-if="addForm.platform === 'bdlp'">
                <a-radio value="VAL" :disabled="banBdlpValidRun">有效跑</a-radio>
                <a-radio value="FREE">自由跑</a-radio>
              </template>
              <template v-else-if="['keep', 'gd'].includes(addForm.platform)">
                <a-radio value="1">自由跑</a-radio>
              </template>
              <template v-else-if="addForm.platform === 'ypsj'">
                <a-radio value="1">阳光跑</a-radio>
                <a-radio value="2">自由跑</a-radio>
              </template>
              <template v-else-if="addForm.platform === 'xbd'">
                <a-radio value="1">学分跑</a-radio>
                <a-radio value="4">休闲跑</a-radio>
              </template>
              <template v-else-if="addForm.platform === 'ymty'">
                <a-radio value="4">晨跑</a-radio>
                <a-radio value="5">长跑</a-radio>
                <a-radio value="6">重修</a-radio>
                <a-radio value="2">自由跑</a-radio>
              </template>
              <template v-else-if="addForm.platform === 'yyd'">
                <a-radio value="valid">阳光跑</a-radio>
              </template>
              <template v-else-if="addForm.platform === 'sdxy'">
                <a-radio value="SUN" :disabled="addForm.is_term_out === 1">阳光跑</a-radio>
                <a-radio value="FREE">自由跑</a-radio>
              </template>
              <template v-else-if="addForm.platform === 'ydsjxy'">
                <a-radio value="1">计分跑</a-radio>
                <a-radio value="4">自由跑</a-radio>
              </template>
            </a-radio-group>
            <a-tooltip
              v-if="addForm.platform === 'bdlp' && addForm.is_term_out === 1"
              position="top"
              :trigger="['hover', 'click']"
              content="该学生学期可能已结束，只可跑自由跑，请确认学生规则，仍可自行选择有效跑"
            >
              <a-button type="text" size="small" class="help-trigger warning">
                <template #icon><IconInfoCircle /></template>
                学期提示
              </a-button>
            </a-tooltip>
            <a-tooltip
              v-if="!isEdit && showBdlpValidDisabledAlert"
              position="top"
              :trigger="['hover', 'click']"
              :content="bdlpValidDisabledText"
            >
              <a-button type="text" size="small" class="help-trigger danger">
                <template #icon><IconInfoCircle /></template>
                有效跑提示
              </a-button>
            </a-tooltip>
            <a-tooltip
              v-if="!isEdit && showBdlpFreeRunTermWarning"
              position="top"
              :trigger="['hover', 'click']"
              content="自由跑不关联有效成绩，一般用于完成老师私下布置的任务，请确认学生需求"
            >
              <a-button type="text" size="small" class="help-trigger warning">
                <template #icon><IconInfoCircle /></template>
                自由跑说明
              </a-button>
            </a-tooltip>
            <a-tooltip
              v-if="!isEdit && addForm.platform === 'bdlp' && addForm.run_type === 'VAL' && addForm.is_term_before === 1"
              position="top"
              :trigger="['hover', 'click']"
              :content="`学期开始日期为：${addForm.term_start || bdlpStartDate || '-'}`"
            >
              <a-button type="text" size="small" class="help-trigger warning">
                <template #icon><IconInfoCircle /></template>
                学期开始
              </a-button>
            </a-tooltip>
            <a-tooltip
              v-if="addForm.platform === 'sdxy' && addForm.run_type === 'SUN' && addForm.is_term_before === 1"
              position="top"
              :trigger="['hover', 'click']"
              :content="`学期开始日期为：${addForm.term_start || '-'}`"
            >
              <a-button type="text" size="small" class="help-trigger warning">
                <template #icon><IconInfoCircle /></template>
                学期开始
              </a-button>
            </a-tooltip>
            <a-tooltip
              v-if="addForm.platform === 'ydsjxy' && addForm.run_type === '1' && ydsjxyWeekCountGoal > 0 && ydsjxyWeekCountGoal < 7"
              position="top"
              :trigger="['hover', 'click']"
              :content="`每周计分有效天数上限 ${ydsjxyWeekCountGoal} 天`"
            >
              <a-button type="text" size="small" class="help-trigger warning">
                <template #icon><IconInfoCircle /></template>
                有效天数
              </a-button>
            </a-tooltip>
          </div>
        </a-form-item>

        <!-- 跑步区域 -->
        <a-form-item v-if="(!isEdit && shouldShowZoneSelector) || (isEdit && ['bdlp', 'keep', 'gd', 'ymty', 'yyd', 'ypsj', 'xbd', 'sdxy', 'ydsjxy'].includes(addForm.platform))" :label="addForm.platform === 'xbd' ? '围栏' : '跑步区域'" :required="addForm.platform !== 'xbd'">
          <div class="zone-action-row">
            <!-- 小步点(xbd)：围栏可选，绑定 fence_id；无围栏时该学生 fences 为空，可不选直接下单 -->
            <a-select
              v-if="addForm.platform === 'xbd'"
              v-model="addForm.fence_id" placeholder="默认跑区（无围栏可不选）" allow-clear
              class="full-width"
            >
              <a-option v-for="item in zoneOptions" :key="item.fence_id" :value="item.fence_id" :label="item.name" />
            </a-select>
            <a-select
              v-else-if="['keep', 'gd', 'ypsj'].includes(addForm.platform)"
              v-model="addForm.zone_id" placeholder="搜索跑步区域" allow-search
              :filter-option="false" :remote-filter="true" :loading="zoneLoading"
              class="full-width" @search="handleKeepZoneSearch" @change="handleKeepZoneChange"
            >
              <a-option v-for="item in zoneOptions" :key="item.zone_id" :value="item.zone_id" :label="item.name" />
            </a-select>
            <a-select
              v-else-if="addForm.platform === 'yyd'"
              v-model="addForm.run_rule_item_id"
              placeholder="请选择跑步区域"
              class="full-width"
              @change="handleYydRunRuleItemChangeLocal"
            >
              <a-option
                v-for="item in zoneOptions"
                :key="item.run_rule_item_id"
                :value="item.run_rule_item_id"
                :label="formatYydZoneLabel(item)"
              />
            </a-select>
            <a-tag v-else-if="addForm.platform === 'ydsjxy' && !isAdmin" color="arcoblue">
              {{ addForm.zone_name || addForm.school_name || '默认跑区' }}
            </a-tag>
            <a-select
              v-else
              v-model="addForm.zone_id"
              placeholder="请选择跑步区域"
              class="full-width"
              :disabled="isEdit && addForm.platform === 'bdlp'"
              @change="handleZoneChangeLocal"
            >
              <a-option
                v-for="item in zoneOptions"
                :key="item.zone_id"
                :value="addForm.platform === 'ydsjxy' ? String(item.zone_id) : item.zone_id"
                :label="addForm.platform === 'bdlp'
                  ? formatBdlpZoneLabel(item)
                  : (addForm.platform === 'sdxy'
                      ? formatSdxyZoneLabel(item)
                      : (addForm.platform === 'ydsjxy' ? formatYdsjxyZoneLabel(item) : item.name))"
              />
            </a-select>
            <template v-if="['keep', 'gd', 'ypsj'].includes(addForm.platform)">
              <a-button :disabled="!addForm.zone_id" @click="openKeepZoneView">
                <template #icon><IconEye /></template>
                查看
              </a-button>
              <a-button type="primary" @click="openKeepZoneCreate">
                <template #icon><IconPlus /></template>
                新建
              </a-button>
            </template>
          </div>
        </a-form-item>

        <!-- 悦跑世界(ypsj)：计划选择 run_rule_id -->
        <a-form-item v-if="addForm.platform === 'ypsj' && (userInfo || isEdit)" label="跑步计划" required>
          <a-select v-model="addForm.run_rule_id" placeholder="请选择计划" class="full-width" @change="handleYpsjRunRuleChangeLocal">
            <a-option v-for="item in ypsjRunRuleOptions" :key="item.run_rule_id" :value="item.run_rule_id" :label="item.name || item.run_rule_id" />
          </a-select>
        </a-form-item>

        <a-form-item v-if="addForm.platform === 'sdxy' && (userInfo || isEdit)" label="跑步计划" required>
          <a-select
            v-model="addForm.run_rule_id"
            placeholder="请选择跑步计划"
            class="full-width"
            :disabled="isEdit"
            @change="handleSdxyRunRuleChangeLocal"
          >
            <a-option
              v-for="item in sdxyRunRuleOptions"
              :key="item.run_rule_id"
              :value="item.run_rule_id"
              :label="item.label || item.name || item.run_rule_id"
            />
          </a-select>
        </a-form-item>

        <!-- 公里数 -->
        <a-form-item label="单次公里数" required>
          <div class="flex-wrap-container">
            <a-input-number
              v-model="addForm.dis" :min="distanceMin" :max="distanceMax" :step="0.1"
              :precision="['keep', 'gd'].includes(addForm.platform) && preciseMode === 'custom' ? 2 : 1"
              :disabled="isEdit" class="flex-item-grow"
            >
              <template #suffix>公里</template>
            </a-input-number>
            <a-tooltip
              v-if="addForm.platform === 'bdlp' && bdlpDifferDistance"
              position="top"
              :trigger="['hover', 'click']"
              :content="bdlpDistanceHintText"
            >
              <a-button type="text" size="small" class="help-trigger warning">
                <template #icon><IconInfoCircle /></template>
                公里限制
              </a-button>
            </a-tooltip>
            <a-tooltip
              v-if="['keep', 'gd'].includes(addForm.platform)"
              position="top"
              :content="isEdit ? '编辑订单时不可修改精准模式' : '开启后跑步记录显示的公里数等于下单时的公里数，不会随机增加多余公里数，可精确到 0.01 公里'"
            >
              <a-tag
                :color="preciseMode === 'custom' ? 'green' : 'gray'"
                class="precise-mode-tag"
                :class="{ 'is-disabled': isEdit }"
                @click="toggleKeepPreciseMode"
              >
                <template #icon><span style="font-size: 14px;">{{ preciseMode === 'custom' ? '☑' : '☐' }}</span></template>
                精准模式
              </a-tag>
            </a-tooltip>
          </div>
        </a-form-item>

        <div v-if="addForm.platform === 'sdxy' && addForm.run_type === 'SUN' && addForm.max_day_valid > 1" class="subtle-help-row">
          <a-tooltip :content="`每天有效总次数上限为 ${addForm.max_day_valid} 次`" :trigger="['hover', 'click']">
            <a-button type="text" size="small" class="help-trigger warning">
              <template #icon><IconInfoCircle /></template>
              每日有效次数
            </a-button>
          </a-tooltip>
        </div>

        <!-- bdlp 配速 -->
        <template v-if="['bdlp'].includes(addForm.platform)">
          <a-form-item label="配速" required>
            <a-radio-group v-model="paceMode" type="button">
              <a-radio value="default">默认</a-radio>
              <a-radio value="custom">自定义</a-radio>
            </a-radio-group>
          </a-form-item>
          <a-form-item v-if="paceMode === 'custom'" label="配速范围">
            <div style="display: flex; flex-direction: column; gap: 8px; width: 100%;">
              <div class="flex-wrap-container">
                <a-input
                  v-model="bdlpMinPaceText"
                  class="flex-item-grow"
                  placeholder="最快配速"
                  @change="commitBdlpPace('min')"
                  @blur="commitBdlpPace('min')"
                />
                <span style="color: var(--color-text-3);">至</span>
                <a-input
                  v-model="bdlpMaxPaceText"
                  class="flex-item-grow"
                  placeholder="最慢配速"
                  @change="commitBdlpPace('max')"
                  @blur="commitBdlpPace('max')"
                />
              </div>
              <div class="field-hint">
                按秒填写，例如 360 表示 {{ formatSecToMinSec(360) }} /公里
              </div>
            </div>
          </a-form-item>
          <div v-if="addForm.run_type === 'VAL' && addForm.max_day_valid > 1" class="subtle-help-row">
            <a-tooltip
              position="top"
              :trigger="['hover', 'click']"
              :content="`每天有效总次数上限为 ${addForm.max_day_valid} 次`"
            >
              <a-button type="text" size="small" class="help-trigger warning">
                <template #icon><IconInfoCircle /></template>
                有效次数
              </a-button>
            </a-tooltip>
          </div>
        </template>

        <!-- keep 配速/步频/卡路里 -->
        <template v-if="['keep', 'gd'].includes(addForm.platform)">
          <a-form-item label="配速">
            <div class="pace-mode-switch">
              <button
                type="button"
                class="pace-mode-switch__item"
                :class="{ 'is-active': keepSpeedMode === 'range' }"
                @click="setKeepSpeedMode('range')"
              >
                范围
              </button>
              <button
                type="button"
                class="pace-mode-switch__item"
                :class="{ 'is-active': keepSpeedMode === 'middle' }"
                @click="setKeepSpeedMode('middle')"
              >
                大致
              </button>
            </div>
          </a-form-item>
          <a-form-item label="配速设置">
            <div style="display: flex; flex-direction: column; gap: 8px; width: 100%;">
              <div :style="{ display: keepSpeedMode === 'range' ? 'block' : 'none' }">
                <div class="flex-wrap-container">
                  <a-input
                    v-model="keepMinPaceText"
                    class="flex-item-grow"
                    placeholder="最快配速"
                    @change="commitKeepPace('min')"
                    @blur="commitKeepPace('min')"
                  />
                  <span style="color: var(--color-text-3);">至</span>
                  <a-input
                    v-model="keepMaxPaceText"
                    class="flex-item-grow"
                    placeholder="最慢配速"
                    @change="commitKeepPace('max')"
                    @blur="commitKeepPace('max')"
                  />
                </div>
                <div class="field-hint">可输入 0806、806、8.1 或 08:06，表示 8 分 06 秒/公里</div>
              </div>
              <div :style="{ display: keepSpeedMode === 'middle' ? 'block' : 'none' }">
                <a-input
                  v-model="keepMiddlePaceText"
                  class="full-width"
                  placeholder="平均配速"
                  @change="commitKeepMiddlePace"
                  @blur="commitKeepMiddlePace"
                />
                <div class="field-hint">
                  会自动生成 {{ formatSecToMinSec(addForm.min_minute) }} ~ {{ formatSecToMinSec(addForm.max_minute) }} 的配速范围
                </div>
              </div>
            </div>
          </a-form-item>
          <a-form-item label="步频区间">
            <div class="flex-wrap-container">
              <a-input-number v-model="addForm.min_step_frequency" :min="frequencyConfig.min_value" :max="Number(addForm.max_step_frequency) - Number(frequencyConfig.min_range || 0)" :step="1" class="flex-item-grow">
                <template #append>步/分</template>
              </a-input-number>
              <span style="color: var(--color-text-3);">至</span>
              <a-input-number v-model="addForm.max_step_frequency" :min="Number(addForm.min_step_frequency) + Number(frequencyConfig.min_range || 0)" :max="frequencyConfig.max_value" :step="1" class="flex-item-grow">
                <template #append>步/分</template>
              </a-input-number>
            </div>
          </a-form-item>
          <a-form-item label="消耗卡路里">
            <div class="flex-wrap-container">
              <a-radio-group v-model="addForm.calorie_mode" type="button">
                <a-radio value="default">默认</a-radio>
                <a-radio value="custom">每公里</a-radio>
              </a-radio-group>
              <a-input-number v-if="addForm.calorie_mode === 'custom'" v-model="addForm.calorie" :min="0" :max="150" :step="0.1" :precision="2" class="flex-item-grow">
                <template #append>大卡/公里</template>
              </a-input-number>
              <a-tooltip position="top" content="每公里消耗的卡路里，默认 0 使用平台默认值">
                <a-tag style=" flex-shrink: 0;cursor: pointer;">平台默认</a-tag>
              </a-tooltip>
            </div>
          </a-form-item>
          <a-form-item v-if="addForm.platform === 'keep'" label="累计爬升">
            <div class="flex-wrap-container">
              <a-radio-group v-model="addForm.climb_mode" type="button">
                <a-radio value="hide">隐藏</a-radio>
                <a-radio value="default">默认</a-radio>
                <a-radio value="custom">自定义</a-radio>
              </a-radio-group>
              <a-input-number v-if="addForm.climb_mode === 'custom'" v-model="addForm.climb_height" :min="0" :step="1" :precision="0" class="flex-item-grow">
                <template #append>米</template>
              </a-input-number>
            </div>
          </a-form-item>
          <a-form-item label="固定起点">
            <a-checkbox v-model="addForm.is_fix_start">跑步起点使用跑区绘制的起点</a-checkbox>
          </a-form-item>
        </template>

        <!-- 时间分配子组件 -->
        <TaskTimeAllocator
          ref="taskAllocatorRef"
          :task-list="addForm.task_list"
          :is-edit="isEdit"
          :initial-run-count="editRunCount"
          :time-slot-list="taskAllocatorTimeSlotList"
          :start-date="taskAllocatorStartDate"
          :later-now="taskAllocatorLaterNow"
          @update:task-list="handleTaskListUpdate"
        />
      </template>
    </a-form>

    <template #footer>
      <div class="responsive-footer">
        <div class="footer-info">
          <SportsPriceSummary
            v-if="!isEdit && addForm.task_list.length > 0"
            :amount="totalPrice"
            label="合计价格"
          />
          <div v-else-if="isEdit && addForm.task_list.length > 0">
            <span style="font-size: 14px; color: var(--color-text-2);">已分配：</span>
            <a-tag color="blue">{{ addForm.task_list.length }} 次</a-tag>
          </div>
          <div v-else-if="isEdit">
            <span style=" font-size: 13px;color: var(--color-text-3);">未重新分配时间</span>
          </div>
          <div v-else></div>
        </div>

        <div class="footer-actions">
          <a-button v-if="!taskAllocatorEditing && addForm.task_list.length > 0" v-throttle-click @click="taskAllocatorRef?.startEditing()">重新分配</a-button>
          <a-button v-if="taskAllocatorEditing && addForm.task_list.length > 0" v-throttle-click @click="taskAllocatorRef?.stopEditing()">收起分配区</a-button>
          <a-button v-throttle-click @click="handleClose">取消</a-button>
          <a-button v-throttle-click type="primary" :loading="submitLoading" :disabled="!canSubmitOrder" @click="handleSubmit">
            {{ isEdit ? '确认修改' : '确认下单' }}
          </a-button>
        </div>
      </div>
    </template>
  </a-modal>

  <KeepZoneDrawer
    ref="keepZoneDrawerRef"
    :is-mobile="isMobileModal"
    :platform="zoneDrawerPlatform"
    @add-zone="handleKeepZoneCreated"
  />
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconEye, IconPlus } from '@arco-design/web-vue/es/icon'
import IconInfoCircle from '@arco-design/web-vue/es/icon/icon-info-circle'
import { computed, reactive, ref, watch } from 'vue'
import http from '@/utils/http'
import SportsOptionLabel from '../../components/SportsOptionLabel.vue'
import SportsPriceSummary from '../../components/SportsPriceSummary.vue'
import { useSportsPriceScale } from '../../composables/useSportsPriceScale'
import { useWhaleOrderSubmit } from '../composables/useWhaleOrderSubmit'
import { useWhaleUserQuery } from '../composables/useWhaleUserQuery'
import { getPlatformColor, getPlatformName, normalizeKeepPaceSec, parseLooseBool } from '../utils'
import GeetestChallenge from './GeetestChallenge.vue'
import KeepZoneDrawer from './KeepZoneDrawer.vue'
import TaskTimeAllocator from './TaskTimeAllocator.vue'

interface WhaleListItem {
  code: string
  name: string
  basePrice?: string | number
  calcType?: 'TS' | 'KM'
  needPassword?: boolean
  color?: string
  banVal?: boolean
}

interface Props {
  whaleList?: WhaleListItem[]
  choiceConfigs?: Record<string, any>
  waitForChoiceConfigs?: () => Promise<void>
  isMobileModal: boolean
  isAdmin?: boolean
}

defineOptions({ name: 'AddOrderModal' })

const props = withDefaults(defineProps<Props>(), {
  whaleList: () => [],
  choiceConfigs: () => ({})
})

const emit = defineEmits<{
  (e: 'success'): void
}>()

const visible = ref(false)
const isEdit = ref(false)
const { formatSportsPrice } = useSportsPriceScale()

// 表单数据
const addForm = reactive<Record<string, any>>({
  id: '',
  platform: 'bdlp',
  user_account: '',
  pass: '',
  student_id: '',
  real_student_id: '',
  run_type: 'VAL',
  dis: 1.0,
  zone_id: '',
  zone_name: '',
  school_name: '',
  task_list: [] as any[],
  agg_order_id: '',
  uid: '',
  upstream_uid: '',
  is_jrxy: 0,
  is_auth: 0,
  auth_type: '',
  auth_time: '',
  jrxy_school_name: '',
  phone: '',
  password: '',
  code: '',
  pic_code: '',
  repair: 0,
  min_minute: 5,
  max_minute: 10,
  is_precise: 0,
  min_step_frequency: 100,
  max_step_frequency: 200,
  calorie: 0,
  calorie_mode: 'default',
  climb_mode: 'hide',
  climb_height: 0,
  is_fix_start: false,
  school_id: '',
  number: '',
  run_rule_item_id: '',
  fence_id: '',
  run_rule_id: '',
  gt_valid_uuid: '',
  min_sec: 180,
  max_sec: 600,
  device: null,
  is_term_before: 0,
  is_term_out: 0,
  term_start: '',
  term_end: '',
  max_day_valid: 0,
  _bdlpCustomsChanged: false,
  _keepZoneChanged: false,
  _keepPaceChanged: false,
  _keepAccuracyChanged: false,
  _keepCustomsChanged: false,
  _gdZoneChanged: false,
  _gdCustomsChanged: false,
  _gdOriginalCustoms: {},
  _ymtyZoneChanged: false,
  _yydRunRuleItemChanged: false,
  _sdxyZoneChanged: false,
  _sdxyRunRuleChanged: false
})

// 配速 & 精准模式
const paceMode = ref<'default' | 'custom'>('default')
const preciseMode = ref<'default' | 'custom'>('default')
const bdlpMinPaceText = ref('')
const bdlpMaxPaceText = ref('')
const keepSpeedMode = ref<'range' | 'middle'>('range')
const keepMinPaceText = ref('')
const keepMaxPaceText = ref('')
const keepMiddlePaceText = ref('')
const KEEP_DEFAULT_MIDDLE_SEC = 360
const currentChoiceConfig = computed(() => props.choiceConfigs[addForm.platform] || {})
const speedConfig = computed(() => currentChoiceConfig.value.speed_config || {})
const frequencyConfig = computed(() => currentChoiceConfig.value.frequency_config || {})

// Composables
const {
  queryLoading,
  userInfo,
  zoneOptions,
  zoneLoading,
  schoolOptions,
  schoolLoading,
  minSec,
  maxSec,
  bdlpTimeSlotList,
  bdlpStartDate,
  bdlpLaterNow,
  ymtyTimeSlotList,
  ymtyStartDate,
  ymtyLaterNow,
  yydTimeSlotList,
  yydStartDate,
  yydLaterNow,
  gdTimeSlotList,
  gdStartDate,
  gdLaterNow,
  sdxyTimeSlotList,
  sdxyStartDate,
  sdxyLaterNow,
  ydsjxyTimeSlotList,
  ydsjxyStartDate,
  ydsjxyLaterNow,
  ydsjxyGtParams,
  ydsjxyGtLoading,
  ymtyCaptchaVisible,
  ymtyCaptchaImage,
  ymtyCaptchaLoading,
  keepUseCaptcha,
  keepCaptchaSec,
  keepCaptchaLoading,
  getUserInfo,
  sendKeepCaptcha,
  fetchYmtyCaptcha,
  handleSchoolSearch,
  handleKeepZoneSearch,
  handleKeepZoneChange,
  handleZoneChange,
  handleYydRunRuleItemChange,
  handleSdxyRunRuleChange,
  handleYdsjxyRunTypeChange,
  completeYdsjxyGeetest,
  prepareYdsjxyGeetest,
  handleBdlpRunTypeChange,
  handleYmtyRunTypeChange,
  handleYmtyRepairChange,
  updateRunRule,
  loadEditData: loadEditDataQuery,
  resetQuery,
  applyXbdRunRule
} = useWhaleUserQuery(addForm)

const { submitLoading, submitOrder } = useWhaleOrderSubmit(
  addForm,
  () => isEdit.value,
  paceMode,
  preciseMode
)

// 编辑模式状态
const editInfoLoading = ref(false)
const editRefuncCnt = ref(0)
const editRunCount = ref(0)
const originalBdlpCustoms = ref({ min_sec: '0', max_sec: '0' })
const originalKeepState = ref<Record<string, any>>({})
const originalGdState = ref<Record<string, any>>({})
const originalYmtyState = ref<Record<string, any>>({})
const originalYydState = ref<Record<string, any>>({})
const originalSdxyState = ref<Record<string, any>>({})
const emptyTimeSlotList: any[] = []

// 时间分配子组件 ref
const taskAllocatorRef = ref<InstanceType<typeof TaskTimeAllocator> | null>(null)
const keepZoneDrawerRef = ref<InstanceType<typeof KeepZoneDrawer> | null>(null)
const taskAllocatorEditing = computed(() => taskAllocatorRef.value?.editing ?? false)
const lookupLocked = computed(() => !isEdit.value && Boolean(userInfo.value))
const canSubmitOrder = computed(() => {
  if (!isEdit.value) return addForm.task_list.length > 0
  if (['bdlp', 'keep', 'gd', 'ymty', 'yyd', 'ypsj', 'xbd', 'sdxy', 'ydsjxy'].includes(addForm.platform)) return true
  return addForm.task_list.length > 0
})
const taskAllocatorTimeSlotList = computed(() => {
  if (addForm.platform === 'bdlp') return bdlpTimeSlotList.value
  if (addForm.platform === 'ymty') return ymtyTimeSlotList.value
  if (addForm.platform === 'yyd') return yydTimeSlotList.value
  if (addForm.platform === 'gd') return gdTimeSlotList.value
  if (addForm.platform === 'sdxy') return sdxyTimeSlotList.value
  if (addForm.platform === 'ydsjxy') return ydsjxyTimeSlotList.value
  return emptyTimeSlotList
})
const taskAllocatorStartDate = computed(() => {
  if (addForm.platform === 'bdlp') return bdlpStartDate.value
  if (addForm.platform === 'ymty') return ymtyStartDate.value
  if (addForm.platform === 'yyd') return yydStartDate.value
  if (addForm.platform === 'gd') return gdStartDate.value
  if (addForm.platform === 'sdxy') return sdxyStartDate.value
  if (addForm.platform === 'ydsjxy') return ydsjxyStartDate.value
  return null
})
const taskAllocatorLaterNow = computed(() => {
  if (addForm.platform === 'bdlp') return bdlpLaterNow.value
  if (addForm.platform === 'ymty') return ymtyLaterNow.value
  if (addForm.platform === 'yyd') return yydLaterNow.value
  if (addForm.platform === 'gd') return gdLaterNow.value
  if (addForm.platform === 'sdxy') return sdxyLaterNow.value
  if (addForm.platform === 'ydsjxy') return ydsjxyLaterNow.value
  return true
})
const zoneDrawerPlatform = computed(() => ['gd', 'ypsj', 'xbd'].includes(addForm.platform) ? addForm.platform : 'keep')

// 当前平台配置
const currentPlatformConfig = computed<WhaleListItem>(() =>
  props.whaleList.find((item) => item.code === addForm.platform) as WhaleListItem || {} as WhaleListItem
)
const currentPlatformPrice = computed(() => Number(currentPlatformConfig.value?.basePrice || 0))
const currentNeedPassword = computed(() => currentPlatformConfig.value?.needPassword ?? false)
const banBdlpValidRun = computed(() =>
  addForm.platform === 'bdlp' && (Boolean(currentPlatformConfig.value?.banVal) || !userInfo.value?.run_rule)
)
const showBdlpValidDisabledAlert = computed(() =>
  addForm.platform === 'bdlp' && Boolean(userInfo.value) && banBdlpValidRun.value
)
const bdlpValidDisabledText = computed(() =>
  currentPlatformConfig.value?.banVal ? '停止下单有效跑' : '该学生没有有效跑规则，当前只能选择自由跑'
)
const showBdlpFreeRunTermWarning = computed(() =>
  addForm.platform === 'bdlp'
  && addForm.run_type === 'FREE'
  && Boolean(userInfo.value?.run_rule)
  && addForm.is_term_out !== 1
)
const shouldShowZoneSelector = computed(() => {
  if (addForm.platform !== 'bdlp') return true
  return Boolean(userInfo.value)
})
const currentStudentId = computed(() => addForm.real_student_id || addForm.student_id)
const showRunRuleAction = computed(() =>
  Boolean(currentStudentId.value) && ['bdlp', 'ymty', 'yyd', 'xbd', 'ypsj', 'sdxy'].includes(addForm.platform)
)
const checkRecordLoading = ref(false)
const showCheckRecordAction = computed(() =>
  Boolean(currentStudentId.value) && ['bdlp', 'yyd', 'ydsjxy'].includes(addForm.platform)
)
const showStudentActionRow = computed(() => showRunRuleAction.value || showCheckRecordAction.value)

const bdlpAuthText = computed(() => {
  if (addForm.platform !== 'bdlp') return ''
  const device = addForm.device || {}
  if (!device || Object.keys(device).length === 0) return '未授权'
  if (device.is_expired) return `${device.login_type_display || '设备'}授权失效`
  const time = device.refresh_at ? formatDisplayTime(device.refresh_at) : ''
  return `${device.login_type_display || '设备'}已授权${time ? `：${time}` : ''}`
})

const bdlpDeviceText = computed(() => {
  const device = addForm.device || {}
  if (!device || Object.keys(device).length === 0) return ''
  if (device.is_real_auth) {
    const os = String(device.ostype) === '1' ? '安卓' : String(device.ostype) === '2' ? '苹果' : ''
    return `${os}已绑`
  }
  const prefix = Number(device.pt) === 2 ? 'I' : Number(device.pt) === 1 ? 'A' : ''
  return `${prefix}未绑设备`
})

const bdlpDifferDistance = computed(() => {
  const list = bdlpTimeSlotList.value || []
  return list.length > 1 && list.some((item: any, index: number) => index > 0 && Number(item.min_dis) !== Number(list[0].min_dis))
})
const bdlpDistanceHintText = computed(() =>
  (bdlpTimeSlotList.value || [])
    .map((item: any) => `${item.name || '时段'}最少${item.min_dis || item.minDistance || 1}km`)
    .join('；')
)

const distanceMin = 0.1
const distanceMax = computed(() => ['keep', 'gd'].includes(addForm.platform) ? 50 : 15)

// 价格计算
const totalPrice = computed(() => {
  const platform = addForm.platform
  // 补跑加价：宥马 ×1.5，小步点 ×2（与后端一致）
  let multiplier = 1
  if (addForm.repair === 1) {
    if (platform === 'ymty') multiplier = 1.5
    else if (platform === 'xbd') multiplier = 2
    else if (platform === 'ydsjxy') multiplier = 5
  }
  const count = addForm.task_list.length
  const dis = addForm.dis || 0
  const price = currentPlatformPrice.value
  const calcType = currentPlatformConfig.value?.calcType
  // 与后端 calcWhaleSportOrderPrice 完全一致：TS 按次数，其余(KM)按距离
  if (calcType === 'TS') {
    return formatSportsPrice(count * price * multiplier)
  }
  return formatSportsPrice(price * dis * count * multiplier)
})

// 工具函数
const formatSecToMinSec = (sec: number) => {
  const m = Math.floor(sec / 60)
  const s = sec % 60
  return `${m}'${s.toString().padStart(2, '0')}"`
}

const clampNumber = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value))

const parsePaceTextToSec = (value: string, fallback: number) => {
  const text = String(value || '').trim()
  if (!text) return fallback
  if (/^\d+(?:\.\d+)?$/.test(text)) {
    const num = Number(text)
    if (num < 60) return Math.round(num * 60)
    return Math.round(num)
  }
  const match = text.match(/(\d\d?)\s*['′:分]?\s*(\d\d?)?/)
  if (!match) return fallback
  const minute = Number(match[1] || 0)
  const second = Number(match[2] || 0)
  if (!Number.isFinite(minute) || !Number.isFinite(second) || second >= 60) return fallback
  return minute * 60 + second
}

const parseKeepPaceTextToSec = (value: string, fallback: number) => {
  const text = String(value || '').trim()
  if (!text) return fallback
  if (text.includes('.') || /^\d{1,2}$/.test(text)) {
    const num = Number(text)
    return Number.isFinite(num) ? Math.round(num * 60) : fallback
  }
  const compact = text.match(/^(\d{1,2})(\d{2})$/)
  if (compact) {
    const second = Number(compact[2])
    return second < 60 ? Number(compact[1]) * 60 + second : fallback
  }
  const match = text.match(/^(\d{1,2})\s*['′:：分m]\s*(\d{1,2})?["″秒s]?$/i)
  if (!match) return fallback
  const minute = Number(match[1] || 0)
  const second = Number(match[2] || 0)
  if (!Number.isFinite(minute) || !Number.isFinite(second) || second >= 60) return fallback
  return minute * 60 + second
}

const syncPaceText = () => {
  bdlpMinPaceText.value = addForm.min_sec ? formatSecToMinSec(Number(addForm.min_sec)) : ''
  bdlpMaxPaceText.value = addForm.max_sec ? formatSecToMinSec(Number(addForm.max_sec)) : ''
}

const syncKeepPaceText = (syncMiddle = false) => {
  const min = normalizeKeepPaceSec(addForm.min_minute, 180)
  const max = normalizeKeepPaceSec(addForm.max_minute, 480)
  addForm.min_minute = min
  addForm.max_minute = max
  keepMinPaceText.value = formatSecToMinSec(min)
  keepMaxPaceText.value = formatSecToMinSec(max)
  if (syncMiddle) {
    keepMiddlePaceText.value = formatSecToMinSec(Math.round((min + max) / 2))
  }
}

const currentKeepMiddlePaceSec = () => {
  return parseKeepPaceTextToSec(keepMiddlePaceText.value, KEEP_DEFAULT_MIDDLE_SEC)
}

const commitBdlpPace = (field: 'min' | 'max') => {
  const fallback = field === 'min' ? Number(addForm.min_sec || minSec.value) : Number(addForm.max_sec || maxSec.value)
  const text = field === 'min' ? bdlpMinPaceText.value : bdlpMaxPaceText.value
  const parsed = parsePaceTextToSec(text, fallback)
  if (field === 'min') {
    addForm.min_sec = clampNumber(parsed, minSec.value, maxSec.value)
  } else {
    addForm.max_sec = clampNumber(parsed, minSec.value, maxSec.value)
  }
  syncPaceText()
}

const commitKeepPace = (field: 'min' | 'max') => {
  const fallback = field === 'min' ? normalizeKeepPaceSec(addForm.min_minute, 180) : normalizeKeepPaceSec(addForm.max_minute, 480)
  const parsed = parseKeepPaceTextToSec(field === 'min' ? keepMinPaceText.value : keepMaxPaceText.value, fallback)
  const min = normalizeKeepPaceSec(speedConfig.value.min_value, 0)
  const max = normalizeKeepPaceSec(speedConfig.value.max_value, Infinity)
  const minRange = Number(speedConfig.value.min_range || 0)
  if (field === 'min') {
    addForm.min_minute = clampNumber(parsed, min, normalizeKeepPaceSec(addForm.max_minute, 480) - minRange)
  } else {
    addForm.max_minute = clampNumber(parsed, normalizeKeepPaceSec(addForm.min_minute, 180) + minRange, max)
  }
  syncKeepPaceText()
}

const commitKeepMiddlePace = () => {
  const minRange = Number(speedConfig.value.min_range || 0)
  const normalRange = normalizeKeepPaceSec(speedConfig.value.noraml_range, Number(addForm.max_minute) - Number(addForm.min_minute))
  const middle = clampNumber(
    parseKeepPaceTextToSec(keepMiddlePaceText.value, currentKeepMiddlePaceSec()),
    normalizeKeepPaceSec(Number(speedConfig.value.min_value) + minRange / 2, 0),
    normalizeKeepPaceSec(Number(speedConfig.value.max_value) - minRange / 2, Infinity)
  )
  addForm.min_minute = Math.ceil(middle - normalRange / 2)
  addForm.max_minute = Math.floor(middle + normalRange / 2)
  keepMiddlePaceText.value = formatSecToMinSec(middle)
  syncKeepPaceText()
}

const setKeepSpeedMode = (mode: 'range' | 'middle') => {
  if (keepSpeedMode.value === mode) return
  keepSpeedMode.value = mode
  if (mode === 'middle' && !keepMiddlePaceText.value) {
    keepMiddlePaceText.value = formatSecToMinSec(KEEP_DEFAULT_MIDDLE_SEC)
  }
}

const toggleKeepPreciseMode = () => {
  if (isEdit.value) return
  preciseMode.value = preciseMode.value === 'custom' ? 'default' : 'custom'
  addForm.is_precise = preciseMode.value === 'custom' ? 1 : 0
  if (preciseMode.value !== 'custom') {
    addForm.dis = Math.round(Number(addForm.dis || 0) * 10) / 10
  }
}

function formatDisplayTime(value: string) {
  if (!value) return ''
  const date = new Date(String(value).replace(/-/g, '/'))
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString('zh-CN', { hour12: false }).replace(/\//g, '-')
}

const formatBdlpZoneLabel = (zone: any) => {
  return zone?.name || zone?.school?.name || '-'
}

const formatSdxyZoneLabel = (zone: any) => {
  const school = zone?.sub_school?.school?.name || zone?.school?.name || zone?.school_name || ''
  const name = zone?.name || zone?.zone_name || '-'
  return school && school !== name ? `${school}${name}` : name
}

const formatYdsjxyZoneLabel = (zone: any) => {
  const zoneAliases = [
    zone?.zone_id,
    zone?.zoneId,
    zone?.id,
    zone?.value,
    zone?.code,
    zone?.zone_code,
    zone?.zoneCode,
    zone?.zone?.zone_id,
    zone?.zone?.zoneId,
    zone?.zone?.id,
    zone?.zone?.value,
    zone?.zone?.code,
    zone?.zone?.zone_code,
    zone?.zone?.zoneCode
  ]
    .map((item) => String(item ?? '').trim())
    .filter(Boolean)
  const zoneID = zoneAliases[0] || ''
  const names = [
    zone?.name,
    zone?.zone_name,
    zone?.zoneName,
    zone?.zone?.name,
    zone?.zone?.zone_name,
    zone?.zone?.zoneName,
    zone?.title,
    zone?.school?.name,
    zone?.zone?.school?.name,
    zone?.sub_school?.name,
    zone?.sub_school?.school?.name,
    zone?.label
  ]
    .map((item) => String(item ?? '').trim())
    .filter(Boolean)
  const name = names.find((item) => !zoneAliases.includes(item)) || names[0] || zoneID || '-'
  if (typeof zone?.can_run !== 'boolean') return name
  return `${zone.can_run ? '已经可跑' : '暂不可跑'} |${name}`
}

const formatYydZoneLabel = (zone: any) => {
  const name = zone?.name || zone?.zone?.name || '当前跑区'
  const minDis = Number(zone?.min_dis || 0)
  return minDis > 0 ? `${name} / ${minDis}km` : name
}

const currentKeepZone = () => {
  const matched = zoneOptions.value.find((item: any) => String(item.zone_id) === String(addForm.zone_id))
  if (matched) return matched
  if (!addForm.zone_id) return null
  return {
    zone_id: addForm.zone_id,
    name: addForm.zone_name || addForm.school_name || '当前跑区'
  }
}

const openKeepZoneView = () => {
  keepZoneDrawerRef.value?.openView(currentKeepZone())
}

const openKeepZoneCreate = () => {
  keepZoneDrawerRef.value?.openCreate()
}

const normalizeKeepZone = (zone: any) => {
  const source = zone?.zone || zone?.data?.zone || zone?.data || zone || {}
  const zoneId = source.zone_id || source.id || source.zoneId
  if (!zoneId) return null
  return {
    ...source,
    zone_id: String(zoneId),
    name: source.name || source.value || source.zone_name || zone?.name || '新建跑区'
  }
}

const handleKeepZoneCreated = (zone: any) => {
  const nextZone = normalizeKeepZone(zone)
  if (!nextZone) return
  const exists = zoneOptions.value.some((item: any) => String(item.zone_id) === String(nextZone.zone_id))
  zoneOptions.value = exists
    ? zoneOptions.value.map((item: any) => String(item.zone_id) === String(nextZone.zone_id) ? { ...item, ...nextZone } : item)
    : [nextZone, ...zoneOptions.value]
  addForm.zone_id = nextZone.zone_id
  addForm.zone_name = nextZone.name
}

const hasCustomPaceValue = (source: any) =>
  Number(source?.min_sec || 0) > 0 || Number(source?.max_sec || 0) > 0

const pickPaceValue = (primary: any, fallback: any) => {
  const primaryNum = Number(primary || 0)
  if (primaryNum > 0) return primaryNum
  const fallbackNum = Number(fallback || 0)
  return fallbackNum > 0 ? fallbackNum : 0
}

const normalizePaceCustoms = (source: any = {}, customs: any = {}) => ({
  min_sec: String(pickPaceValue(source?.min_sec, customs?.min_sec)),
  max_sec: String(pickPaceValue(source?.max_sec, customs?.max_sec))
})

const normalizeKeepCustoms = (customs: any = {}) => {
  const climbHeight = customs.climb_height ?? -1
  return {
    climb_height: String(climbHeight),
    is_fix_start: parseLooseBool(customs.is_fix_start),
    km_calorie: String(customs.km_calorie ?? 0),
    max_duration: String(customs.max_duration ?? 0),
    min_duration: String(customs.min_duration ?? 0),
    max_frequency: String(customs.max_frequency ?? 200),
    min_frequency: String(customs.min_frequency ?? 100)
  }
}

const currentKeepCustoms = () => {
  const climbMode = addForm.climb_mode || 'hide'
  return normalizeKeepCustoms({
    climb_height: climbMode === 'custom'
      ? String(addForm.climb_height ?? 0)
      : (climbMode === 'default' ? '0' : '-1'),
    is_fix_start: Boolean(addForm.is_fix_start),
    km_calorie: addForm.calorie_mode === 'custom' ? String(addForm.calorie ?? 0) : '0',
    max_duration: '0',
    min_duration: '0',
    max_frequency: String(addForm.max_step_frequency),
    min_frequency: String(addForm.min_step_frequency)
  })
}

const applyKeepCustomsToForm = (customs: any = {}) => {
  const normalized = normalizeKeepCustoms(customs)
  addForm.min_step_frequency = Number(normalized.min_frequency)
  addForm.max_step_frequency = Number(normalized.max_frequency)
  addForm.calorie = Number(normalized.km_calorie) || 0
  addForm.calorie_mode = Number(normalized.km_calorie) > 0 ? 'custom' : 'default'
  addForm.climb_height = Number(normalized.climb_height) > 0 ? Number(normalized.climb_height) : 0
  addForm.climb_mode = normalized.climb_height === '-1'
    ? 'hide'
    : (normalized.climb_height === '0' ? 'default' : 'custom')
  addForm.is_fix_start = normalized.is_fix_start
}

const rememberKeepState = (source: any = {}, customs: any = {}) => {
  originalKeepState.value = {
    zone_id: String(addForm.zone_id || source.zone_id || source.zone?.zone_id || ''),
    min_minute: String(normalizeKeepPaceSec(source.min_minute ?? addForm.min_minute, 180)),
    max_minute: String(normalizeKeepPaceSec(source.max_minute ?? addForm.max_minute, 480)),
    is_accuracy_dis: source.is_accuracy_dis == null ? (preciseMode.value === 'custom') : parseLooseBool(source.is_accuracy_dis),
    customs: normalizeKeepCustoms(customs)
  }
}

const hasKeepCustomsChanged = () => {
  const original = (originalKeepState.value.customs || normalizeKeepCustoms()) as Record<string, any>
  const current = currentKeepCustoms() as Record<string, any>
  return Object.keys(current).some((key) => String(current[key]) !== String(original[key]))
}

const hasKeepEditOrderChange = () => {
  if (!isEdit.value || addForm.platform !== 'keep') return true
  addForm._keepZoneChanged = String(addForm.zone_id || '') !== String(originalKeepState.value.zone_id || '')
  addForm._keepPaceChanged = String(normalizeKeepPaceSec(addForm.min_minute, 180)) !== String(originalKeepState.value.min_minute || '')
    || String(normalizeKeepPaceSec(addForm.max_minute, 480)) !== String(originalKeepState.value.max_minute || '')
  addForm._keepAccuracyChanged = (preciseMode.value === 'custom') !== Boolean(originalKeepState.value.is_accuracy_dis)
  addForm._keepCustomsChanged = hasKeepCustomsChanged()
  return addForm.task_list.length > 0
    || addForm._keepZoneChanged
    || addForm._keepPaceChanged
    || addForm._keepAccuracyChanged
    || addForm._keepCustomsChanged
}

const normalizeGdCustoms = (customs: any = {}) => ({
  min_duration: String(customs.min_duration ?? 0),
  max_duration: String(customs.max_duration ?? 0),
  min_frequency: String(customs.min_frequency ?? 100),
  max_frequency: String(customs.max_frequency ?? 200),
  km_calorie: String(customs.km_calorie ?? 0),
  climb_height: String(customs.climb_height ?? 0),
  is_fix_start: parseLooseBool(customs.is_fix_start),
  min_minute: String(normalizeKeepPaceSec(customs.min_minute ?? addForm.min_minute, 180)),
  max_minute: String(normalizeKeepPaceSec(customs.max_minute ?? addForm.max_minute, 480)),
  is_accuracy_dis: parseLooseBool(customs.is_accuracy_dis)
})

const currentGdCustoms = () => normalizeGdCustoms({
  ...(isEdit.value ? (addForm._gdOriginalCustoms || {}) : {}),
  min_duration: (isEdit.value ? addForm._gdOriginalCustoms?.min_duration : undefined) ?? '0',
  max_duration: (isEdit.value ? addForm._gdOriginalCustoms?.max_duration : undefined) ?? '0',
  min_frequency: String(addForm.min_step_frequency),
  max_frequency: String(addForm.max_step_frequency),
  km_calorie: addForm.calorie_mode === 'custom' ? String(addForm.calorie ?? 0) : '0',
  climb_height: (isEdit.value ? addForm._gdOriginalCustoms?.climb_height : undefined) ?? '0',
  is_fix_start: Boolean(addForm.is_fix_start),
  min_minute: normalizeKeepPaceSec(addForm.min_minute, 180),
  max_minute: normalizeKeepPaceSec(addForm.max_minute, 480),
  is_accuracy_dis: preciseMode.value === 'custom'
})

const applyGdCustomsToForm = (customs: any = {}) => {
  const normalized = normalizeGdCustoms(customs)
  addForm._gdOriginalCustoms = normalized
  addForm.min_step_frequency = Number(normalized.min_frequency)
  addForm.max_step_frequency = Number(normalized.max_frequency)
  addForm.calorie = Number(normalized.km_calorie) || 0
  addForm.calorie_mode = Number(normalized.km_calorie) > 0 ? 'custom' : 'default'
  addForm.is_fix_start = normalized.is_fix_start
  addForm.min_minute = normalizeKeepPaceSec(normalized.min_minute, 180)
  addForm.max_minute = normalizeKeepPaceSec(normalized.max_minute, 480)
  preciseMode.value = normalized.is_accuracy_dis ? 'custom' : 'default'
  addForm.is_precise = normalized.is_accuracy_dis ? 1 : 0
}

const rememberGdState = (source: any = {}, customs: any = {}) => {
  originalGdState.value = {
    zone_id: String(addForm.zone_id || source.zone_id || source.zone?.zone_id || ''),
    customs: normalizeGdCustoms(customs)
  }
}

const hasGdCustomsChanged = () => {
  const original = (originalGdState.value.customs || normalizeGdCustoms()) as Record<string, any>
  const current = currentGdCustoms() as Record<string, any>
  return Object.keys(current).some((key) => String(current[key]) !== String(original[key]))
}

const hasGdEditOrderChange = () => {
  if (!isEdit.value || addForm.platform !== 'gd') return true
  addForm._gdZoneChanged = String(addForm.zone_id || '') !== String(originalGdState.value.zone_id || '')
  addForm._gdCustomsChanged = hasGdCustomsChanged()
  return addForm.task_list.length > 0 || addForm._gdZoneChanged || addForm._gdCustomsChanged
}

const rememberYmtyState = () => {
  originalYmtyState.value = {
    zone_id: String(addForm.zone_id || '')
  }
}

const hasYmtyEditOrderChange = () => {
  if (!isEdit.value || addForm.platform !== 'ymty') return true
  addForm._ymtyZoneChanged = String(addForm.zone_id || '') !== String(originalYmtyState.value.zone_id || '')
  return addForm.task_list.length > 0 || addForm._ymtyZoneChanged
}

const rememberYydState = () => {
  originalYydState.value = {
    run_rule_item_id: String(addForm.run_rule_item_id || '')
  }
}

const hasYydEditOrderChange = () => {
  if (!isEdit.value || addForm.platform !== 'yyd') return true
  addForm._yydRunRuleItemChanged = String(addForm.run_rule_item_id || '') !== String(originalYydState.value.run_rule_item_id || '')
  return addForm.task_list.length > 0 || addForm._yydRunRuleItemChanged
}

const currentBdlpCustoms = () => paceMode.value === 'custom'
  ? normalizePaceCustoms({ min_sec: addForm.min_sec, max_sec: addForm.max_sec })
  : { min_sec: '0', max_sec: '0' }

const draftBdlpCustoms = () => {
  if (paceMode.value !== 'custom') return { min_sec: '0', max_sec: '0' }
  return normalizePaceCustoms({
    min_sec: parsePaceTextToSec(bdlpMinPaceText.value, Number(addForm.min_sec || minSec.value)),
    max_sec: parsePaceTextToSec(bdlpMaxPaceText.value, Number(addForm.max_sec || maxSec.value))
  })
}

const hasBdlpCustomsDraftChanged = () => {
  const current = draftBdlpCustoms()
  return current.min_sec !== originalBdlpCustoms.value.min_sec
    || current.max_sec !== originalBdlpCustoms.value.max_sec
}

const hasBdlpCustomsChanged = () => {
  const current = currentBdlpCustoms()
  return current.min_sec !== originalBdlpCustoms.value.min_sec
    || current.max_sec !== originalBdlpCustoms.value.max_sec
}

const hasBdlpEditOrderChange = () => {
  if (!isEdit.value || addForm.platform !== 'bdlp') return true
  if (addForm.task_list.length > 0) return true
  return hasBdlpCustomsChanged()
}

const resetAllocatedTasks = (autoOpen = false) => {
  addForm.task_list = []
  taskAllocatorRef.value?.reset()
  if (autoOpen) {
    setTimeout(() => taskAllocatorRef.value?.startEditing(), 0)
  }
}

const isSameTaskList = (left: any[] = [], right: any[] = []) => {
  if (left.length !== right.length) return false
  return left.every((item, index) => String(item?.start_time || '') === String(right[index]?.start_time || ''))
}

const handleTaskListUpdate = (list: any[]) => {
  const next = Array.isArray(list) ? list : []
  if (isSameTaskList(addForm.task_list, next)) return
  addForm.task_list = next
}

// 仅覆盖原先包含这两项检查的平台；ypsj/xbd 等平台行为保持不变
const TASK_VALIDATED_PLATFORMS = ['bdlp', 'keep', 'gd', 'ymty', 'yyd', 'sdxy', 'ydsjxy']

const validateTaskListBeforeSubmit = () => {
  if (!TASK_VALIDATED_PLATFORMS.includes(addForm.platform)) return true
  if (isEdit.value && addForm.task_list.length > 0 && addForm.task_list.length !== editRefuncCnt.value) {
    Message.warning('请设置与可修改次数相同的次数')
    return false
  }
  return Boolean(taskAllocatorRef.value?.validateTaskSpacing(addForm.task_list) ?? true)
}

const validateBdlpBeforeSubmit = () => {
  if (addForm.platform !== 'bdlp') return true
  if (isEdit.value) {
    if (paceMode.value === 'custom' && hasBdlpCustomsDraftChanged()) {
      commitBdlpPace('min')
      commitBdlpPace('max')
      if (Number(addForm.min_sec) < minSec.value || Number(addForm.max_sec) > maxSec.value || Number(addForm.min_sec) > Number(addForm.max_sec)) {
        Message.warning('请填写正确的配速范围')
        return false
      }
    }
    return true
  }
  if (!/^\d+$/.test(String(addForm.phone || ''))) {
    Message.warning('请输入正确的乐跑ID')
    return false
  }
  if (addForm.is_jrxy === 1 && !addForm.jrxy_school_name && !addForm.school_name) {
    Message.warning('请输入今日校园学生学校名称')
    return false
  }
  if (!addForm.student_id) {
    Message.warning('请先查询学生信息')
    return false
  }
  if (!addForm.zone_id) {
    Message.warning('请选择跑步区域')
    return false
  }
  if (Number(addForm.dis || 0) < distanceMin || Number(addForm.dis || 0) > distanceMax.value) {
    Message.warning(`单次公里数需在 ${distanceMin} ~ ${distanceMax.value} 公里之间`)
    return false
  }
  if (paceMode.value === 'custom') {
    commitBdlpPace('min')
    commitBdlpPace('max')
    if (Number(addForm.min_sec) < minSec.value || Number(addForm.max_sec) > maxSec.value || Number(addForm.min_sec) > Number(addForm.max_sec)) {
      Message.warning('请填写正确的配速范围')
      return false
    }
  }
  return true
}

const validateKeepBeforeSubmit = () => {
  if (addForm.platform !== 'keep') return true
  if (!isEdit.value && !addForm.student_id) {
    Message.warning('请先查询学生信息')
    return false
  }
  if (!addForm.zone_id) {
    Message.warning('请选择跑步区域')
    return false
  }
  if (keepSpeedMode.value === 'middle') {
    commitKeepMiddlePace()
  } else {
    commitKeepPace('min')
    commitKeepPace('max')
  }
  if (Number(addForm.max_minute) - Number(addForm.min_minute) < Number(speedConfig.value.min_range || 0)) {
    Message.warning('请填写正确的配速范围')
    return false
  }
  if (Number(addForm.max_step_frequency) - Number(addForm.min_step_frequency) < Number(frequencyConfig.value.min_range || 0)) {
    Message.warning('请填写正确的步频区间')
    return false
  }
  return true
}

const validateGdBeforeSubmit = () => {
  if (addForm.platform !== 'gd') return true
  if (!isEdit.value && !addForm.student_id) {
    Message.warning('请先查询学生信息')
    return false
  }
  if (!addForm.zone_id) {
    Message.warning('请选择跑步区域')
    return false
  }
  if (Number(addForm.dis || 0) <= 0) {
    Message.warning('请填写正确的单次公里数')
    return false
  }
  if (keepSpeedMode.value === 'middle') {
    commitKeepMiddlePace()
  } else {
    commitKeepPace('min')
    commitKeepPace('max')
  }
  if (Number(addForm.max_minute) - Number(addForm.min_minute) < Number(speedConfig.value.min_range || 0)) {
    Message.warning('请填写正确的配速范围')
    return false
  }
  if (Number(addForm.max_step_frequency) - Number(addForm.min_step_frequency) < Number(frequencyConfig.value.min_range || 0)) {
    Message.warning('请填写正确的步频区间')
    return false
  }
  return true
}

const validateYmtyBeforeSubmit = () => {
  if (addForm.platform !== 'ymty') return true
  if (!isEdit.value && !addForm.student_id) {
    Message.warning('请先查询学生信息')
    return false
  }
  if (!addForm.zone_id) {
    Message.warning('请选择跑步区域')
    return false
  }
  if (!addForm.run_type) {
    Message.warning('请选择跑步类型')
    return false
  }
  if (Number(addForm.dis || 0) <= 0) {
    Message.warning('请填写正确的单次公里数')
    return false
  }
  return true
}

const validateYydBeforeSubmit = () => {
  if (addForm.platform !== 'yyd') return true
  if (!isEdit.value && !addForm.student_id) {
    Message.warning('请先查询学生信息')
    return false
  }
  if (!addForm.school_id && !isEdit.value) {
    Message.warning('请先选择学校')
    return false
  }
  if (!addForm.run_rule_item_id) {
    Message.warning('请选择跑步区域')
    return false
  }
  if (addForm.run_type !== 'valid') {
    addForm.run_type = 'valid'
  }
  if (Number(addForm.dis || 0) <= 0) {
    Message.warning('请填写正确的单次公里数')
    return false
  }
  return true
}

const validateSdxyBeforeSubmit = () => {
  if (addForm.platform !== 'sdxy') return true
  if (!addForm.student_id) {
    Message.warning('请先查询学生信息')
    return false
  }
  if (!addForm.zone_id) {
    Message.warning('请选择跑步区域')
    return false
  }
  if (!addForm.run_rule_id) {
    Message.warning('请选择跑步计划')
    return false
  }
  if (!['SUN', 'FREE'].includes(String(addForm.run_type))) {
    Message.warning('请选择正确的跑步类型')
    return false
  }
  if (Number(addForm.dis || 0) < distanceMin || Number(addForm.dis || 0) > distanceMax.value) {
    Message.warning(`单次公里数需在 ${distanceMin} ~ ${distanceMax.value} 公里之间`)
    return false
  }
  return true
}

const validateYdsjxyBeforeSubmit = () => {
  if (addForm.platform !== 'ydsjxy') return true
  if (!userInfo.value) {
    Message.warning('请先查询学生信息')
    return false
  }
  if (!addForm.zone_id) {
    Message.warning('请选择默认跑区')
    return false
  }
  if (!['1', '4'].includes(String(addForm.run_type))) {
    Message.warning('请选择正确的跑步类型')
    return false
  }
  if (Number(addForm.dis || 0) < distanceMin || Number(addForm.dis || 0) > distanceMax.value) {
    Message.warning(`单次公里数需在 ${distanceMin} ~ ${distanceMax.value} 公里之间`)
    return false
  }
  return true
}

const hasSdxyEditOrderChange = () => {
  if (!isEdit.value || addForm.platform !== 'sdxy') return true
  addForm._sdxyZoneChanged = String(addForm.zone_id || '') !== String(originalSdxyState.value.zone_id || '')
  addForm._sdxyRunRuleChanged = false
  return addForm.task_list.length > 0 || addForm._sdxyZoneChanged
}

const getCurrentStudentId = () => {
  const studentId = addForm.real_student_id || addForm.student_id
  if (!studentId) {
    Message.warning('未获取到学生信息，请先查询或等待编辑信息加载完成')
    return ''
  }
  return studentId
}

const handleCheckRecordList = async () => {
  if (checkRecordLoading.value) return
  const studentId = getCurrentStudentId()
  if (!studentId) {
    return
  }
  checkRecordLoading.value = true
  try {
    const res: any = await http.post(`/whale/${addForm.platform}/check_record`, { student_id: studentId })
    Message.success(res.message || '提交成功，请稍后查看任务列表')
  } finally {
    checkRecordLoading.value = false
  }
}

const handleUpdateRunRuleConfirm = async () => {
  if (addForm.platform !== 'bdlp') {
    await updateRunRule()
    if (!isEdit.value && ['ymty', 'yyd', 'ypsj', 'sdxy'].includes(addForm.platform)) {
      resetAllocatedTasks(Boolean(userInfo.value))
    }
    return
  }
  const studentId = getCurrentStudentId()
  if (!studentId) return
  await updateRunRule()
  if (!isEdit.value) {
    resetAllocatedTasks(Boolean(userInfo.value))
  }
}

const toggleKeepCaptchaLogin = () => {
  keepUseCaptcha.value = !keepUseCaptcha.value
  addForm.code = ''
}

const handleGetUserInfo = async () => {
  if (['keep', 'gd'].includes(addForm.platform)) {
    await props.waitForChoiceConfigs?.()
  }
  if (!isEdit.value && !userInfo.value) {
    applyChoiceDefaults()
  }
  await getUserInfo()
  if (addForm.platform === 'bdlp' && userInfo.value) {
    if (banBdlpValidRun.value && addForm.run_type === 'VAL') {
      addForm.run_type = 'FREE'
      await handleBdlpRunTypeChange()
    }
    syncPaceText()
    resetAllocatedTasks(true)
  }
  if (addForm.platform === 'keep' && userInfo.value) {
    addForm.run_type = '1'
    syncKeepPaceText()
    resetAllocatedTasks(true)
  }
  if (addForm.platform === 'gd' && userInfo.value) {
    addForm.run_type = '1'
    syncKeepPaceText()
    resetAllocatedTasks(true)
  }
  if (addForm.platform === 'ymty' && userInfo.value) {
    resetAllocatedTasks(true)
  }
  if (addForm.platform === 'yyd' && userInfo.value) {
    addForm.run_type = 'valid'
    resetAllocatedTasks(true)
  }
  if (addForm.platform === 'sdxy' && userInfo.value) {
    handleSdxyRunRuleChange(addForm.run_rule_id)
    resetAllocatedTasks(true)
  }
  if (addForm.platform === 'ydsjxy' && userInfo.value) {
    handleYdsjxyRunTypeChange()
    resetAllocatedTasks(true)
  }
}

async function handleYdsjxyGeetestSuccess(validation: Record<string, any> | false) {
  await completeYdsjxyGeetest(validation)
  if (userInfo.value) resetAllocatedTasks(true)
}

const handleBdlpRunTypeChangeLocal = async () => {
  await handleBdlpRunTypeChange()
  if (addForm.platform === 'bdlp') {
    addForm.dis = Math.max(Number(addForm.dis || 0), distanceMin)
    syncPaceText()
  }
  resetAllocatedTasks(true)
}

const handleYmtyRunTypeChangeLocal = () => {
  handleYmtyRunTypeChange()
  resetAllocatedTasks(true)
}

const handleYmtyRepairChangeLocal = () => {
  handleYmtyRepairChange()
  resetAllocatedTasks(Boolean(userInfo.value))
}

const handleYdsjxyRepairChangeLocal = () => {
  handleYdsjxyRunTypeChange()
  resetAllocatedTasks(!isEdit.value && Boolean(userInfo.value))
}

const handleYydRunRuleItemChangeLocal = (value: any) => {
  handleYydRunRuleItemChange(value)
  resetAllocatedTasks(!isEdit.value && Boolean(userInfo.value))
}

const handleZoneChangeLocal = (value: any) => {
  handleZoneChange(value)
  if (addForm.platform === 'sdxy') {
    resetAllocatedTasks(!isEdit.value && Boolean(userInfo.value))
  }
}

const handleRunTypeChangeLocal = async () => {
  if (addForm.platform === 'bdlp') {
    await handleBdlpRunTypeChangeLocal()
    return
  }
  if (addForm.platform === 'ymty') {
    handleYmtyRunTypeChangeLocal()
  }
  if (addForm.platform === 'xbd') {
    // 小步点切换学分跑/休闲跑时，按 rule[run_type] 重算公里数与时段
    applyXbdRunRule()
    resetAllocatedTasks(!isEdit.value && Boolean(userInfo.value))
  }
  if (addForm.platform === 'sdxy') {
    handleSdxyRunRuleChange(addForm.run_rule_id)
    resetAllocatedTasks(!isEdit.value && Boolean(userInfo.value))
  }
  if (addForm.platform === 'ydsjxy') {
    handleYdsjxyRunTypeChange()
    resetAllocatedTasks(!isEdit.value && Boolean(userInfo.value))
  }
}

const handleXbdRepairChangeLocal = () => {
  // 小步点补跑：仅影响价格(后端 ×2)与起始日期，这里重置任务分配
  resetAllocatedTasks(!isEdit.value && Boolean(userInfo.value))
}

// 悦跑世界计划选项：来自查询返回的 run_rule_lst
const ypsjRunRuleOptions = computed<any[]>(() => {
  const lst = (userInfo.value as any)?.run_rule_lst
  return Array.isArray(lst) ? lst : []
})

const sdxyRunRuleOptions = computed<any[]>(() => {
  const list = (userInfo.value as any)?.run_rule_lst
  return Array.isArray(list) ? list : []
})

const ydsjxyWeekCountGoal = computed(() => {
  const rule = (userInfo.value as any)?.rule_args?.[String(addForm.run_type || '1')]?.runRuleModel
  return Number(rule?.weekCountGoal || 0)
})

const handleYpsjRunRuleChangeLocal = (value: any) => {
  const item = ypsjRunRuleOptions.value.find((r: any) => r.run_rule_id === value)
  if (item) {
    // 选中计划后：zone_id 取该计划的 zone_id，公里数取 min_dis
    if (item.zone_id) addForm.zone_id = item.zone_id
    if (item.min_dis != null) addForm.dis = Number(item.min_dis) || addForm.dis
  }
  resetAllocatedTasks(!isEdit.value && Boolean(userInfo.value))
}

const handleSdxyRunRuleChangeLocal = (value: any) => {
  handleSdxyRunRuleChange(value)
  resetAllocatedTasks(!isEdit.value && Boolean(userInfo.value))
}

const getDefaultRunType = (platform: string) =>
  ['keep', 'gd', 'ypsj', 'xbd', 'ydsjxy'].includes(platform)
    ? '1'
    : (platform === 'sdxy' ? 'SUN' : (platform === 'ymty' ? '2' : (platform === 'yyd' ? 'valid' : 'VAL')))

const resetBdlpLookupFields = () => {
  addForm.phone = ''
  addForm.is_jrxy = 0
  addForm.jrxy_school_name = ''
  addForm.student_id = ''
  addForm.real_student_id = ''
  addForm.upstream_uid = ''
  addForm.zone_id = ''
  addForm.zone_name = ''
  addForm.school_name = ''
  addForm.run_rule_item_id = ''
  addForm.run_type = 'VAL'
  addForm.dis = 1.0
  addForm.task_list = []
  addForm.is_auth = 0
  addForm.auth_type = ''
  addForm.auth_time = ''
  addForm.device = null
  addForm.is_term_before = 0
  addForm.is_term_out = 0
  addForm.term_start = ''
  addForm.term_end = ''
  addForm.max_day_valid = 0
  addForm.gt_valid_uuid = ''
  addForm._sdxyZoneChanged = false
  addForm._sdxyRunRuleChanged = false
  addForm._bdlpCustomsChanged = false
  paceMode.value = 'default'
  bdlpMinPaceText.value = ''
  bdlpMaxPaceText.value = ''
  resetQuery()
  resetAllocatedTasks()
}

const resetCommonLookupFields = () => {
  const platform = addForm.platform
  addForm.user_account = ''
  addForm.phone = ''
  addForm.password = ''
  addForm.code = ''
  addForm.pic_code = ''
  addForm.student_id = ''
  addForm.real_student_id = ''
  addForm.upstream_uid = ''
  addForm.zone_id = ''
  addForm.zone_name = ''
  addForm.school_name = ''
  addForm.run_rule_item_id = ''
  addForm.run_type = getDefaultRunType(platform)
  addForm.dis = 1.0
  addForm.task_list = []
  addForm.school_id = ''
  addForm.number = ''
  addForm.repair = 0
  addForm.min_minute = 5
  addForm.max_minute = 10
  addForm.is_precise = 0
  addForm.min_step_frequency = 100
  addForm.max_step_frequency = 200
  addForm.calorie = 0
  addForm.calorie_mode = 'default'
  addForm.climb_mode = 'hide'
  addForm.climb_height = 0
  addForm.is_fix_start = false
  addForm._keepZoneChanged = false
  addForm._keepPaceChanged = false
  addForm._keepAccuracyChanged = false
  addForm._keepCustomsChanged = false
  addForm._gdZoneChanged = false
  addForm._gdCustomsChanged = false
  addForm._gdOriginalCustoms = {}
  addForm._ymtyZoneChanged = false
  addForm._yydRunRuleItemChanged = false
  addForm._sdxyZoneChanged = false
  addForm._sdxyRunRuleChanged = false
  addForm.gt_valid_uuid = ''
  preciseMode.value = 'default'
  keepSpeedMode.value = 'range'
  keepMinPaceText.value = ''
  keepMaxPaceText.value = ''
  keepMiddlePaceText.value = formatSecToMinSec(KEEP_DEFAULT_MIDDLE_SEC)
  resetQuery()
  applyChoiceDefaults()
  if (['keep', 'gd', 'ypsj', 'xbd'].includes(platform)) {
    syncKeepPaceText()
  }
  resetAllocatedTasks()
}

const handleResetLookup = () => {
  if (addForm.platform === 'bdlp') {
    resetBdlpLookupFields()
    return
  }
  resetCommonLookupFields()
}

// 平台切换
const handlePlatformChange = () => {
  resetQuery()
  const defaultRunType = getDefaultRunType(addForm.platform)
  addForm.student_id = ''
  addForm.real_student_id = ''
  addForm.upstream_uid = ''
  addForm.zone_id = ''
  addForm.zone_name = ''
  addForm.school_name = ''
  addForm.run_rule_item_id = ''
  addForm.run_type = defaultRunType
  addForm.dis = 1.0
  addForm.task_list = []
  addForm.password = ''
  addForm.code = ''
  addForm.pic_code = ''
  addForm.repair = 0
  addForm.min_minute = 5
  addForm.max_minute = 10
  addForm.school_id = ''
  addForm.jrxy_school_name = ''
  addForm.is_precise = 0
  addForm.min_step_frequency = 100
  addForm.max_step_frequency = 200
  addForm.calorie = 0
  addForm.calorie_mode = 'default'
  addForm.climb_mode = 'hide'
  addForm.climb_height = 0
  addForm.is_fix_start = false
  addForm.min_sec = 180
  addForm.max_sec = 600
  addForm.device = null
  addForm.is_term_before = 0
  addForm.is_term_out = 0
  addForm.term_start = ''
  addForm.term_end = ''
  addForm.max_day_valid = 0
  addForm.gt_valid_uuid = ''
  addForm._sdxyZoneChanged = false
  addForm._sdxyRunRuleChanged = false
  addForm._bdlpCustomsChanged = false
  addForm._keepZoneChanged = false
  addForm._keepPaceChanged = false
  addForm._keepAccuracyChanged = false
  addForm._keepCustomsChanged = false
  addForm._gdZoneChanged = false
  addForm._gdCustomsChanged = false
  addForm._gdOriginalCustoms = {}
  addForm._ymtyZoneChanged = false
  addForm._yydRunRuleItemChanged = false
  bdlpMinPaceText.value = ''
  bdlpMaxPaceText.value = ''
  paceMode.value = 'default'
  preciseMode.value = 'default'
  keepSpeedMode.value = 'range'
  keepMinPaceText.value = ''
  keepMaxPaceText.value = ''
  keepMiddlePaceText.value = formatSecToMinSec(KEEP_DEFAULT_MIDDLE_SEC)
  applyChoiceDefaults()
  if (['keep', 'gd', 'ypsj', 'xbd'].includes(addForm.platform)) {
    syncKeepPaceText()
  }
  resetAllocatedTasks()
}

// 重置表单
const resetForm = (platform?: string) => {
  resetQuery()
  const defaultPlatform = props.whaleList.find((item) => item.code === platform)?.code || props.whaleList[0]?.code || 'bdlp'
  const defaultRunType = getDefaultRunType(defaultPlatform)
  editRefuncCnt.value = 0
  editRunCount.value = 1
  taskAllocatorRef.value?.reset()
  originalBdlpCustoms.value = { min_sec: '0', max_sec: '0' }
  originalKeepState.value = {}
  originalGdState.value = {}
  originalYmtyState.value = {}
  originalYydState.value = {}
  originalSdxyState.value = {}

  Object.assign(addForm, {
    id: '',
    platform: defaultPlatform,
    user_account: '',
    pass: '',
    student_id: '',
    real_student_id: '',
    run_type: defaultRunType,
    dis: 1.0,
    zone_id: '',
    zone_name: '',
    school_name: '',
    task_list: [],
    agg_order_id: '',
    uid: '',
    upstream_uid: '',
    is_jrxy: 0,
    is_auth: 0,
    auth_type: '',
    auth_time: '',
    jrxy_school_name: '',
    phone: '',
    password: '',
    code: '',
    pic_code: '',
    repair: 0,
    min_minute: 5,
    max_minute: 10,
    school_id: '',
    number: '',
    run_rule_item_id: '',
    fence_id: '',
    run_rule_id: '',
    gt_valid_uuid: '',
    min_sec: 180,
    max_sec: 600,
    device: null,
    is_term_before: 0,
    is_term_out: 0,
    term_start: '',
    term_end: '',
    max_day_valid: 0,
    _bdlpCustomsChanged: false,
    is_precise: 0,
    min_step_frequency: 100,
    max_step_frequency: 200,
    calorie: 0,
    calorie_mode: 'default',
    climb_mode: 'hide',
    climb_height: 0,
    is_fix_start: false,
    _keepZoneChanged: false,
    _keepPaceChanged: false,
    _keepAccuracyChanged: false,
    _keepCustomsChanged: false,
    _gdZoneChanged: false,
    _gdCustomsChanged: false,
    _gdOriginalCustoms: {},
    _ymtyZoneChanged: false,
    _yydRunRuleItemChanged: false,
    _sdxyZoneChanged: false,
    _sdxyRunRuleChanged: false
  })

  paceMode.value = 'default'
  preciseMode.value = 'default'
  keepSpeedMode.value = 'range'
  bdlpMinPaceText.value = ''
  bdlpMaxPaceText.value = ''
  keepMinPaceText.value = ''
  keepMaxPaceText.value = ''
  keepMiddlePaceText.value = formatSecToMinSec(KEEP_DEFAULT_MIDDLE_SEC)
  applyChoiceDefaults()
}

// 加载编辑数据
const loadEditData = async (record: any) => {
  editRefuncCnt.value = 0
  editInfoLoading.value = true
  addForm._bdlpCustomsChanged = false
  addForm._keepZoneChanged = false
  addForm._keepPaceChanged = false
  addForm._keepAccuracyChanged = false
  addForm._keepCustomsChanged = false
  addForm._gdZoneChanged = false
  addForm._gdCustomsChanged = false
  addForm._gdOriginalCustoms = {}
  addForm._ymtyZoneChanged = false
  addForm._yydRunRuleItemChanged = false
  addForm._sdxyZoneChanged = false
  addForm._sdxyRunRuleChanged = false
  taskAllocatorRef.value?.reset()

  const recordCustoms = record.customs || record.sub_order?.customs || {}
  const recordHasCustomPace = ['bdlp', 'yyd'].includes(record.platform)
    && (hasCustomPaceValue(record) || hasCustomPaceValue(recordCustoms))
  if (recordHasCustomPace) {
    paceMode.value = 'custom'
  } else {
    paceMode.value = 'default'
  }

  try {
    if (['keep', 'gd'].includes(record.platform)) {
      await props.waitForChoiceConfigs?.()
    }
    const info = await loadEditDataQuery(record)
    const editableCount = Number(info.refund_cnt ?? info.cnt ?? 0)
    editRunCount.value = editableCount
    editRefuncCnt.value = editableCount
    const infoCustoms = info.customs || info.sub_order?.customs || {}
    const infoHasCustomPace = ['bdlp', 'yyd'].includes(addForm.platform)
      && (hasCustomPaceValue(info) || hasCustomPaceValue(infoCustoms))
    if (recordHasCustomPace || infoHasCustomPace) {
      paceMode.value = 'custom'
    } else if (['bdlp', 'yyd'].includes(addForm.platform)) {
      paceMode.value = 'default'
    }
    originalBdlpCustoms.value = infoHasCustomPace
      ? normalizePaceCustoms(info, infoCustoms)
      : (recordHasCustomPace ? normalizePaceCustoms(record, recordCustoms) : { min_sec: '0', max_sec: '0' })
    if (addForm.platform === 'bdlp' && paceMode.value === 'custom') {
      addForm.min_sec = Number(originalBdlpCustoms.value.min_sec) || minSec.value
      addForm.max_sec = Number(originalBdlpCustoms.value.max_sec) || maxSec.value
    }
    if (addForm.platform === 'keep') {
      const keepSource = info.sub_order || info
      const keepCustoms = keepSource.customs || info.customs || recordCustoms
      addForm.min_minute = normalizeKeepPaceSec(keepSource.min_minute ?? addForm.min_minute, 180)
      addForm.max_minute = normalizeKeepPaceSec(keepSource.max_minute ?? addForm.max_minute, 480)
      preciseMode.value = parseLooseBool(keepSource.is_accuracy_dis) ? 'custom' : 'default'
      applyKeepCustomsToForm(keepCustoms)
      rememberKeepState(keepSource, keepCustoms)
      syncKeepPaceText()
    }
    if (addForm.platform === 'gd') {
      const gdSource = info.sub_order || info
      const gdCustoms = gdSource.customs || info.customs || recordCustoms
      applyGdCustomsToForm(gdCustoms)
      rememberGdState(gdSource, gdCustoms)
      syncKeepPaceText()
    }
    if (addForm.platform === 'ymty') {
      rememberYmtyState()
    }
    if (addForm.platform === 'yyd') {
      rememberYydState()
    }
    if (addForm.platform === 'sdxy') {
      originalSdxyState.value = {
        zone_id: String(addForm.zone_id || ''),
        run_rule_id: String(addForm.run_rule_id || '')
      }
    }
    syncPaceText()
  } finally {
    editInfoLoading.value = false
  }
}

// 关闭
const handleClose = () => {
  visible.value = false
}

// 提交
const handleSubmit = () => {
  if (!validateBdlpBeforeSubmit()) return
  if (!validateKeepBeforeSubmit()) return
  if (!validateGdBeforeSubmit()) return
  if (!validateYmtyBeforeSubmit()) return
  if (!validateYydBeforeSubmit()) return
  if (!validateSdxyBeforeSubmit()) return
  if (!validateYdsjxyBeforeSubmit()) return
  if (!validateTaskListBeforeSubmit()) return
  if (isEdit.value && addForm.platform === 'bdlp') {
    addForm._bdlpCustomsChanged = hasBdlpCustomsChanged()
    if (!hasBdlpEditOrderChange()) {
      Message.warning('未修改')
      return
    }
  } else if (isEdit.value && addForm.platform === 'keep') {
    if (!hasKeepEditOrderChange()) {
      Message.warning('未修改')
      return
    }
  } else if (isEdit.value && addForm.platform === 'gd') {
    if (!hasGdEditOrderChange()) {
      Message.warning('未修改')
      return
    }
  } else if (isEdit.value && addForm.platform === 'ymty') {
    if (!hasYmtyEditOrderChange()) {
      Message.warning('未修改')
      return
    }
  } else if (isEdit.value && addForm.platform === 'yyd') {
    if (!hasYydEditOrderChange()) {
      Message.warning('未修改')
      return
    }
  } else if (isEdit.value && addForm.platform === 'sdxy') {
    if (!hasSdxyEditOrderChange()) {
      Message.warning('未修改')
      return
    }
  } else if (isEdit.value && addForm.platform === 'ydsjxy') {
    if (addForm.task_list.length === 0) {
      Message.warning('请重新分配需要修改的跑步时间')
      return
    }
  } else {
    addForm._bdlpCustomsChanged = false
    addForm._keepZoneChanged = false
    addForm._keepPaceChanged = false
    addForm._keepAccuracyChanged = false
    addForm._keepCustomsChanged = false
    addForm._gdZoneChanged = false
    addForm._gdCustomsChanged = false
    addForm._gdOriginalCustoms = {}
    addForm._ymtyZoneChanged = false
    addForm._yydRunRuleItemChanged = false
    addForm._sdxyZoneChanged = false
    addForm._sdxyRunRuleChanged = false
  }
  submitOrder(() => {
    handleClose()
    emit('success')
  })
}

function applyChoiceDefaults() {
  const defaults = currentChoiceConfig.value.customs_default
  if (!defaults) return
  if (addForm.platform === 'keep') applyKeepCustomsToForm(defaults)
  if (addForm.platform === 'gd') applyGdCustomsToForm(defaults)
  syncKeepPaceText()
}

watch(() => props.choiceConfigs, () => {
  if (!isEdit.value && !userInfo.value && !queryLoading.value) {
    applyChoiceDefaults()
  }
})

// 弹窗关闭自动重置
watch(visible, (val) => {
  if (!val) {
    resetForm()
  }
})

watch(paceMode, (val) => {
  if (addForm.platform !== 'bdlp') return
  if (val === 'custom') {
    const currentMin = Number(addForm.min_sec || 0)
    const currentMax = Number(addForm.max_sec || 0)
    if (!currentMin || currentMin < minSec.value || currentMin > maxSec.value) {
      addForm.min_sec = minSec.value
    }
    if (!currentMax || currentMax > maxSec.value || currentMax < minSec.value) {
      addForm.max_sec = maxSec.value
    }
    syncPaceText()
  } else {
    addForm.min_sec = 0
    addForm.max_sec = 0
    bdlpMinPaceText.value = ''
    bdlpMaxPaceText.value = ''
  }
})

watch([minSec, maxSec], () => {
  if (addForm.platform === 'bdlp' && paceMode.value === 'custom') {
    syncPaceText()
  }
})

const add = (platform?: string) => {
  isEdit.value = false
  resetForm(platform)
  visible.value = true
}

const edit = async (record: any) => {
  isEdit.value = true
  resetForm()
  visible.value = true
  await loadEditData(record)
}

defineExpose({ add, edit })
</script>

<style scoped>
.full-width { width: 100%; }

.ydsjxy-geetest-wrap {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.modal-top-meta {
  display: inline-flex;
  align-items: center;
  height: 28px;
  padding: 0 10px;
  margin-bottom: 12px;
  font-size: 13px;
  color: var(--color-text-2);
  background: var(--color-fill-2);
  border: 1px solid var(--color-border-2);
  border-radius: 4px;
}

.flex-wrap-container {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  width: 100%;
}

.flex-item-grow {
  flex: 1;
  min-width: 120px;
}

.precise-mode-tag {
  cursor: pointer;
  user-select: none;
}

.precise-mode-tag.is-disabled {
  cursor: not-allowed;
  opacity: 0.72;
}

.pace-mode-switch {
  display: inline-flex;
  gap: 4px;
  padding: 4px;
  background: var(--color-fill-2);
  border-radius: 6px;
}

.pace-mode-switch__item {
  min-width: 64px;
  height: 28px;
  padding: 0 14px;
  font-size: 14px;
  line-height: 28px;
  color: var(--color-text-2);
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 4px;
  transition: color 0.15s ease, background-color 0.15s ease, box-shadow 0.15s ease;
}

.pace-mode-switch__item:hover {
  color: rgb(var(--arcoblue-6));
}

.pace-mode-switch__item.is-active {
  font-weight: 500;
  color: rgb(var(--arcoblue-6));
  background: var(--color-bg-2);
  box-shadow: 0 1px 4px rgb(0 0 0 / 8%);
}

.modal-help-row {
  display: flex;
  justify-content: flex-end;
  margin: -4px 0 10px;
}

.inline-control-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  width: 100%;
}

.student-action-inline {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  width: 100%;
}

.keep-login-extra {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: flex-start;
}

.keep-login-toggle {
  height: 24px;
  padding: 0;
  color: rgb(var(--arcoblue-6));
}

.keep-captcha-row {
  display: flex;
  gap: 8px;
  align-items: center;
  width: 100%;
}

.keep-captcha-input {
  flex: 1;
  min-width: 0;
}

.ymty-captcha-row {
  display: flex;
  gap: 8px;
  align-items: center;
  width: 100%;
}

.ymty-captcha-input {
  flex: 1;
  min-width: 0;
}

.ymty-captcha-image {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 108px;
  height: 34px;
  overflow: hidden;
  font-size: 12px;
  color: var(--color-text-3);
  cursor: pointer;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 4px;
}

.ymty-captcha-image img {
  width: 100%;
  height: 100%;
  object-fit: contain;
}

.zone-action-row {
  display: flex;
  gap: 8px;
  align-items: center;
  width: 100%;
}

.zone-action-row .full-width {
  flex: 1;
  min-width: 0;
}

.help-trigger {
  height: 26px;
  padding: 0 6px;
  color: var(--color-text-2);
  border-radius: 4px;
}

.help-trigger:hover {
  color: rgb(var(--arcoblue-6));
  background-color: var(--color-fill-2);
}

.help-trigger.warning {
  color: rgb(var(--orange-6));
}

.help-trigger.danger {
  color: rgb(var(--red-6));
}

.subtle-help-row {
  display: flex;
  justify-content: flex-end;
  margin: -4px 0 12px;
}

.field-hint {
  font-size: 12px;
  line-height: 1.5;
  color: var(--color-text-3);
}

.bdlp-inline-hint {
  margin: -4px 0 12px;
}

.responsive-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.footer-actions {
  display: flex;
  gap: 8px;
}

@media screen and (width <= 576px) {
  .responsive-footer {
    flex-direction: column;
    gap: 12px;
    align-items: stretch;
  }

  .footer-info {
    padding: 8px;
    text-align: center;
    background-color: var(--color-fill-1);
    border-radius: 6px;
  }

  .footer-actions {
    flex-wrap: wrap;
    justify-content: center;
  }

  .footer-actions .arco-btn {
    flex: 1;
    min-width: calc(50% - 8px);
  }

  .zone-action-row {
    flex-wrap: wrap;
  }

  .zone-action-row .arco-btn {
    width: 100%;
  }

  .keep-captcha-row {
    flex-wrap: wrap;
  }

  .keep-captcha-row .arco-btn {
    width: 100%;
  }

  .ymty-captcha-row {
    flex-wrap: wrap;
  }

  .ymty-captcha-input {
    min-width: 160px;
  }
}
</style>
