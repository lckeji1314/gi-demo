<template>
  <a-modal
    :visible="visible"
    :width="isMobile() ? '95vw' : '800px'"
    :mask-closable="false"
    :esc-to-close="false"
    title="免责说明使用条款"
    footer-align="center"
    @update:visible="handleUpdateVisible"
  >
    <div class="agreement-content">
      <div class="agreement-section">
        <div class="section-title">使用条款</div>
        <div class="section-content">
          使用条款适用于本网站。您使用本网站，即表示您同意本使用条款；如果您不同意，请勿使用本网站。在法律允许范围内，本网站保留自行决定任何时候变更本使用条款内容的权利，您有责任定期查看本使用条款的变更。您在变更信息发布之后继续使用本网站，即表示您同意且接受该变更。
        </div>
      </div>

      <div class="agreement-section">
        <div class="section-title">退款说明</div>
        <div class="section-content">
          如订单中途出现问题，不是中途改密码，顶号，恶意提交，嫌弃慢，官方更新，等用户所为等，订单退款需要反馈上级，和货源方协商退款之后，等待24小时内才会自动退款，如果货源方不退款则本站也无法执行退款
          <div class="important">
            货源方突发情况：不限于;跑步;打卡;网课;等等货源方出现问题，都得等货源方恢复才可继续售后！ 货源方跑路，等各种原因导致货源方余额无法消耗，货源方账号内余额和欢乐豆并于差别，本站都无法倒贴赔款！
          </div>
        </div>
      </div>

      <div class="agreement-section">
        <div class="section-title">渠道说明</div>
        <div class="section-content">
          所有渠道都来源于用户推荐，或共同收集github部分项目，只提供渠道，不为渠道做担保，使用有风险选择需谨慎，尽可能根据自己对项目的了解进行提交，本站无法保证渠道方的项目质量等，如执意提交默认你接受了风险！
        </div>
      </div>

      <div class="agreement-section">
        <div class="section-title">免责声明</div>
        <div class="section-content">
          本网站完全出于个人兴趣爱好，结合互联网热心朋友分享，由本人叫朋友代替搭建。
          <div class="important">
            若有信息功能侵犯到您的权益，请及时联系处理
          </div>
          利用本网站所做出的任何行为，与本人无关，本人坚决杜绝违法犯罪行为，若在使用当中发现此类行为，本网站有权对此类账号进行封禁，删除。因使用本网站而引致的任何意外、疏忽、合约毁坏、诽谤、版权或知识产权侵犯及其所造成的任何损失，本人概不负责。
        </div>
      </div>

      <div class="agreement-section">
        <div class="section-title">网站信息及说明</div>
        <div class="section-content">
          本网站在其所在地中华人民共和国香港特别行政区管理及运营本网站。尽管在全世界均可访问本网站，但并非所有通过本网站或在本网站上讨论、提及、供应或提供的功能、产品或服务均可由所有人或在所有地理位置获得。若您选择在中国之外的国家或地区访问本网站，系出于您本人的决定，且您应自行负责遵守适用的当地法律。
        </div>
      </div>

      <div class="agreement-section">
        <div class="section-title">账户安全</div>
        <div class="section-content">
          您可能需要注册/登录本网站账号才能享受本网站提供的某些功能或者服务。对于维护您持有账户信息的保密性，包括您的密码，您承担全部责任；且对于因您未能保持信息安全和保密而在您账户下发生的任何及所有行为，您承担全部责任。
        </div>
      </div>
    </div>

    <template #footer>
      <a-button @click="handleClose">关闭</a-button>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import { isMobile } from '@/utils'

defineOptions({ name: 'UserAgreement' })

withDefaults(defineProps<Props>(), {
  visible: false
})

const emit = defineEmits<Emits>()

interface Props {
  visible?: boolean
}

interface Emits {
  (e: 'update:visible', value: boolean): void
}

const handleUpdateVisible = (value: boolean) => {
  emit('update:visible', value)
}

const handleClose = () => {
  emit('update:visible', false)
}
</script>

<style lang="scss" scoped>
.agreement-content {
  max-height: 60vh;
  padding: 0 4px;
  overflow-y: auto;
}

.agreement-section {
  padding: 20px;
  margin-bottom: 16px;
  background: var(--color-bg-1);
  border-radius: 8px;
  box-shadow: 0 2px 12px 0 rgb(0 0 0 / 10%);
  transition: all 0.3s ease;

  &:hover {
    box-shadow: 0 4px 16px 0 rgb(0 0 0 / 15%);
    transform: translateY(-1px);
  }
}

.section-title {
  display: flex;
  align-items: center;
  padding-bottom: 8px;
  margin-bottom: 12px;
  font-size: 16px;
  font-weight: 600;
  color: var(--color-primary-6);
  border-bottom: 1px solid var(--color-border-2);

  &::before {
    width: 4px;
    height: 14px;
    margin-right: 8px;
    content: "";
    background-color: var(--color-primary-6);
    border-radius: 2px;
  }
}

.section-content {
  font-size: 14px;
  line-height: 1.7;
  color: var(--color-text-2);

  .important {
    padding: 12px;
    margin: 12px 0;
    color: var(--color-danger-6);
    background: var(--color-danger-1);
    border: 1px solid var(--color-danger-3);
    border-radius: 4px;
  }
}

.agreement-footer {
  padding-top: 16px;
  margin-top: 24px;
  text-align: center;
  border-top: 1px solid var(--color-border-2);
}

@media screen and (width <= 768px) {
  .agreement-content {
    max-height: 50vh;
  }

  .agreement-section {
    padding: 16px;
    margin-bottom: 12px;
  }

  .section-title {
    font-size: 14px;
  }

  .section-content {
    font-size: 13px;
  }
}
</style>
