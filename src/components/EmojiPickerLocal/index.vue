<!--
  @file EmojiPicker 本地表情选择器
  @description 使用本地图片资源显示 emoji 表情
-->
<template>
  <div class="local-emoji-picker">
    <!-- 表情网格 -->
    <div class="emoji-grid" @click="handleSelectEmoji">
      <div
        v-for="emoji in allEmojis"
        :key="emoji.code"
        class="emoji-item"
        :data-code="emoji.code"
        :title="emoji.name"
      >
        <img :src="getEmojiUrl(emoji.code)" :alt="emoji.name" />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
const emit = defineEmits<{
  (e: 'select', emoji: { i: string, code: string }): void
}>()

// 将 Unicode 码点转换为字符
const codeToChar = (code: string): string => {
  const hex = code.replace('.png', '')
  const codePoint = Number.parseInt(hex, 16)
  return String.fromCodePoint(codePoint)
}

// 所有表情数据 - 预计算 char
const allEmojis: { code: string, name: string, char: string }[] = [
  // 笑脸
  { code: '1f600.png', name: '大笑', char: '' },
  { code: '1f603.png', name: '微笑', char: '' },
  { code: '1f604.png', name: '笑脸', char: '' },
  { code: '1f60a.png', name: '微笑脸', char: '' },
  { code: '1f60e.png', name: '墨镜', char: '' },
  { code: '1f60d.png', name: '花痴', char: '' },
  { code: '1f618.png', name: '飞吻', char: '' },
  { code: '1f617.png', name: '亲亲', char: '' },
  { code: '1f619.png', name: '恋爱', char: '' },
  { code: '1f61a.png', name: '亲吻', char: '' },
  { code: '1f642.png', name: '微笑', char: '' },
  { code: '1f643.png', name: '哈哈', char: '' },
  { code: '1f644.png', name: '做鬼脸', char: '' },
  { code: '1f621.png', name: '抓狂', char: '' },
  { code: '1f620.png', name: '生气', char: '' },
  { code: '1f61c.png', name: '调皮', char: '' },
  { code: '1f61d.png', name: '难过', char: '' },
  { code: '1f61b.png', name: '可爱', char: '' },
  { code: '1f61e.png', name: '失望', char: '' },
  { code: '1f61f.png', name: '担心', char: '' },
  { code: '1f622.png', name: '哭泣', char: '' },
  { code: '1f623.png', name: '大哭', char: '' },
  { code: '1f624.png', name: '开心', char: '' },
  { code: '1f625.png', name: '失落', char: '' },
  { code: '1f626.png', name: '呜呜', char: '' },
  { code: '1f627.png', name: '尴尬', char: '' },
  { code: '1f628.png', name: '害怕', char: '' },
  { code: '1f629.png', name: '抓狂', char: '' },
  { code: '1f62a.png', name: '睡觉', char: '' },
  { code: '1f62b.png', name: '累', char: '' },
  { code: '1f62d.png', name: '哭', char: '' },
  { code: '1f630.png', name: '晕', char: '' },
  { code: '1f631.png', name: '害怕', char: '' },
  { code: '1f632.png', name: '惊讶', char: '' },
  { code: '1f633.png', name: '脸红', char: '' },
  { code: '1f634.png', name: '睡觉', char: '' },
  { code: '1f635.png', name: '晕', char: '' },
  { code: '1f636.png', name: '无语', char: '' },
  { code: '1f637.png', name: '口罩', char: '' },
  { code: '1f638.png', name: '猫猫笑', char: '' },
  { code: '1f639.png', name: '猫猫哭', char: '' },
  { code: '1f63a.png', name: '猫猫', char: '' },
  { code: '1f63b.png', name: '猫猫爱', char: '' },
  { code: '1f63c.png', name: '猫猫酷', char: '' },
  { code: '1f63d.png', name: '猫猫哭', char: '' },
  { code: '1f63e.png', name: '猫猫生气', char: '' },
  { code: '1f63f.png', name: '猫猫伤心', char: '' },
  { code: '1f640.png', name: '猫猫笑', char: '' },
  // 动物
  { code: '1f436.png', name: '小狗', char: '' },
  { code: '1f431.png', name: '小猫', char: '' },
  { code: '1f42d.png', name: '小老鼠', char: '' },
  { code: '1f439.png', name: '兔子', char: '' },
  { code: '1f430.png', name: '小兔子', char: '' },
  { code: '1f43a.png', name: '狐狸', char: '' },
  { code: '1f438.png', name: '青蛙', char: '' },
  { code: '1f435.png', name: '猴子', char: '' },
  { code: '1f437.png', name: '猪', char: '' },
  { code: '1f43b.png', name: '熊', char: '' },
  { code: '1f43c.png', name: '熊猫', char: '' },
  { code: '1f434.png', name: '马', char: '' },
  { code: '1f433.png', name: '鲸鱼', char: '' },
  { code: '1f42b.png', name: '大象', char: '' },
  { code: '1f418.png', name: '大象', char: '' },
  { code: '1f415.png', name: '狗', char: '' },
  { code: '1f414.png', name: '鸡', char: '' },
  { code: '1f413.png', name: '公鸡', char: '' },
  { code: '1f423.png', name: '小鸡', char: '' },
  { code: '1f427.png', name: '企鹅', char: '' },
  { code: '1f426.png', name: '鸟', char: '' },
  { code: '1f424.png', name: '鸭子', char: '' },
  { code: '1f425.png', name: '小鸭', char: '' },
  { code: '1f407.png', name: '兔子', char: '' },
  { code: '1f406.png', name: '豹子', char: '' },
  { code: '1f405.png', name: '老虎', char: '' },
  { code: '1f404.png', name: '小牛', char: '' },
  { code: '1f403.png', name: '水牛', char: '' },
  { code: '1f402.png', name: '小牛', char: '' },
  { code: '1f401.png', name: '老鼠', char: '' },
  { code: '1f400.png', name: '大老鼠', char: '' },
  { code: '1f43d.png', name: '猪鼻子', char: '' },
  { code: '1f43e.png', name: '脚印', char: '' },
  { code: '1f432.png', name: '青蛙', char: '' },
  // 食物
  { code: '1f34e.png', name: '红苹果', char: '' },
  { code: '1f34f.png', name: '绿苹果', char: '' },
  { code: '1f34a.png', name: '橘子', char: '' },
  { code: '1f34b.png', name: '橙子', char: '' },
  { code: '1f34c.png', name: '柠檬', char: '' },
  { code: '1f34d.png', name: '香蕉', char: '' },
  { code: '1f347.png', name: '葡萄', char: '' },
  { code: '1f348.png', name: '荔枝', char: '' },
  { code: '1f349.png', name: '西瓜', char: '' },
  { code: '1f346.png', name: '茄子', char: '' },
  { code: '1f345.png', name: '番茄', char: '' },
  { code: '1f33d.png', name: '玉米', char: '' },
  { code: '1f33e.png', name: '稻子', char: '' },
  { code: '1f344.png', name: '蘑菇', char: '' },
  { code: '1f330.png', name: '栗子', char: '' },
  { code: '1f35e.png', name: '面包', char: '' },
  { code: '1f356.png', name: '牛排', char: '' },
  { code: '1f357.png', name: '鸡肉', char: '' },
  { code: '1f35f.png', name: '薯条', char: '' },
  { code: '1f355.png', name: '披萨', char: '' },
  { code: '1f354.png', name: '汉堡', char: '' },
  { code: '1f35c.png', name: '米饭', char: '' },
  { code: '1f35d.png', name: '面条', char: '' },
  { code: '1f35b.png', name: '意面', char: '' },
  { code: '1f366.png', name: '冰淇淋', char: '' },
  { code: '1f368.png', name: '蛋糕', char: '' },
  { code: '1f367.png', name: '冰棒', char: '' },
  { code: '1f36a.png', name: '饼干', char: '' },
  { code: '1f36b.png', name: '巧克力', char: '' },
  { code: '1f369.png', name: '甜甜圈', char: '' },
  { code: '1f36e.png', name: '糖果', char: '' },
  { code: '1f36c.png', name: '棒棒糖', char: '' },
  // 运动娱乐
  { code: '1f3c0.png', name: '足球', char: '' },
  { code: '1f3c8.png', name: '橄榄球', char: '' },
  { code: '1f3c6.png', name: '奖杯', char: '' },
  { code: '1f3c5.png', name: '奖牌', char: '' },
  { code: '1f3ae.png', name: '游戏', char: '' },
  { code: '1f3b2.png', name: '骰子', char: '' },
  { code: '1f3b3.png', name: '保龄球', char: '' },
  { code: '1f3b1.png', name: '台球', char: '' },
  { code: '1f3af.png', name: '目标', char: '' },
  { code: '1f3b8.png', name: '吉他', char: '' },
  { code: '1f3b5.png', name: '音乐', char: '' },
  { code: '1f3b6.png', name: '音乐', char: '' },
  { code: '1f3a3.png', name: '钓鱼', char: '' },
  { code: '1f3a4.png', name: '麦克风', char: '' },
  { code: '1f3a7.png', name: '耳机', char: '' },
  { code: '1f3a8.png', name: '电影', char: '' },
  { code: '1f3ac.png', name: '电视', char: '' },
  { code: '1f3ad.png', name: '表演', char: '' },
  { code: '1f3ab.png', name: '票', char: '' },
  // 交通
  { code: '1f697.png', name: '汽车', char: '' },
  { code: '1f699.png', name: '汽车', char: '' },
  { code: '1f68c.png', name: '公交车', char: '' },
  { code: '1f68e.png', name: '电车', char: '' },
  { code: '1f690.png', name: '小巴', char: '' },
  { code: '1f691.png', name: '救护车', char: '' },
  { code: '1f692.png', name: '消防车', char: '' },
  { code: '1f693.png', name: '警车', char: '' },
  { code: '1f696.png', name: '出租车', char: '' },
  { code: '1f695.png', name: '出租车', char: '' },
  { code: '1f681.png', name: '直升机', char: '' },
  { code: '1f682.png', name: '直升机', char: '' },
  { code: '1f683.png', name: '火车', char: '' },
  { code: '1f684.png', name: '高铁', char: '' },
  { code: '1f685.png', name: '地铁', char: '' },
  { code: '1f686.png', name: '火车', char: '' },
  { code: '1f687.png', name: '地铁', char: '' },
  { code: '1f688.png', name: '电车', char: '' },
  { code: '1f689.png', name: '轻轨', char: '' },
  { code: '1f6a2.png', name: '轮船', char: '' },
  { code: '1f6a3.png', name: '船', char: '' },
  { code: '1f6a4.png', name: '船', char: '' },
  { code: '1f6a5.png', name: '红绿灯', char: '' },
  { code: '1f6a7.png', name: '施工', char: '' },
  // 物品
  { code: '1f4f1.png', name: '手机', char: '' },
  { code: '1f4f2.png', name: '手机', char: '' },
  { code: '1f4bb.png', name: '电脑', char: '' },
  { code: '1f4a1.png', name: '灯泡', char: '' },
  { code: '1f4a2.png', name: '想法', char: '' },
  { code: '1f4a3.png', name: '炸弹', char: '' },
  { code: '1f4a4.png', name: 'zzz', char: '' },
  { code: '1f4a5.png', name: '碰撞', char: '' },
  { code: '1f4a6.png', name: '汗', char: '' },
  { code: '1f4a7.png', name: '水滴', char: '' },
  { code: '1f4a8.png', name: '跑步', char: '' },
  { code: '1f4a9.png', name: '便便', char: '' },
  { code: '1f4aa.png', name: '肌肉', char: '' },
  { code: '1f4ab.png', name: '胜利', char: '' },
  { code: '1f4ac.png', name: '说话', char: '' },
  { code: '1f4ad.png', name: '说话', char: '' },
  { code: '1f507.png', name: '静音', char: '' },
  { code: '1f508.png', name: '喇叭', char: '' },
  { code: '1f509.png', name: '声音', char: '' },
  { code: '1f50a.png', name: '大声', char: '' },
  { code: '1f512.png', name: '锁', char: '' },
  { code: '1f513.png', name: '开锁', char: '' },
  // 符号
  { code: '1f493.png', name: '爱心', char: '' },
  { code: '1f49a.png', name: '绿心', char: '' },
  { code: '1f499.png', name: '蓝心', char: '' },
  { code: '1f49c.png', name: '紫心', char: '' },
  { code: '1f49b.png', name: '黄心', char: '' },
  { code: '1f5a4.png', name: '黑心', char: '' },
  { code: '1f44d.png', name: '赞', char: '' },
  { code: '1f44e.png', name: '反对', char: '' },
  { code: '1f44c.png', name: 'OK', char: '' },
  { code: '1f44a.png', name: '拳头', char: '' },
  { code: '1f91d.png', name: '握手', char: '' },
  { code: '1f44f.png', name: '鼓掌', char: '' },
  { code: '1f64f.png', name: '祈祷', char: '' },
  { code: '1f44b.png', name: '挥手', char: '' },
  { code: '1f91a.png', name: '强壮', char: '' },
  { code: '1f919.png', name: '捏', char: '' },
  { code: '1f448.png', name: '左指', char: '' },
  { code: '1f449.png', name: '右指', char: '' },
  { code: '1f446.png', name: '指向上', char: '' },
  { code: '1f447.png', name: '指向下', char: '' },
  { code: '1f449.png', name: '指向右', char: '' },
  { code: '1f448.png', name: '指向左', char: '' },
  // 更多表情
  { code: '1f389.png', name: '庆祝', char: '' },
  { code: '1f38a.png', name: '彩带', char: '' },
  { code: '1f388.png', name: '气球', char: '' },
  { code: '1f38c.png', name: '丝带', char: '' },
  { code: '1f38d.png', name: '樱花', char: '' },
  { code: '1f38e.png', name: '花', char: '' },
  { code: '1f38f.png', name: '花', char: '' },
  { code: '1f390.png', name: '扇子', char: '' },
  { code: '1f391.png', name: '风景', char: '' },
  { code: '1f392.png', name: '书包', char: '' },
  { code: '1f393.png', name: '毕业', char: '' },
  { code: '1f3a0.png', name: '马戏团', char: '' },
  { code: '1f3a1.png', name: '摩天轮', char: '' },
  { code: '1f3a2.png', name: '过山车', char: '' },
  // 自然
  { code: '1f319.png', name: '月亮', char: '' },
  { code: '1f31e.png', name: '太阳', char: '' },
  { code: '1f31f.png', name: '星星', char: '' },
  { code: '1f320.png', name: '流星', char: '' },
  { code: '1f30c.png', name: '月亮', char: '' },
  { code: '1f308.png', name: '彩虹', char: '' },
  { code: '1f307.png', name: '雨', char: '' },
  { code: '1f30a.png', name: '海', char: '' },
  { code: '1f30b.png', name: '火', char: '' },
  { code: '1f300.png', name: '风', char: '' },
  { code: '1f301.png', name: '雾', char: '' },
  { code: '1f302.png', name: '雨伞', char: '' },
  { code: '1f303.png', name: '风景', char: '' },
  { code: '1f304.png', name: '山', char: '' },
  { code: '1f305.png', name: '城市', char: '' },
  { code: '1f306.png', name: '城市', char: '' },
  { code: '1f525.png', name: '火', char: '' },
  { code: '1f4a7.png', name: '水滴', char: '' },
  // 心形
  { code: '1f49d.png', name: '爱心', char: '' },
  { code: '1f49e.png', name: '爱心', char: '' },
  { code: '1f49f.png', name: '爱心', char: '' },
  { code: '1f4a0.png', name: '钻石', char: '' },
  { code: '1f48e.png', name: '戒指', char: '' },
  { code: '1f48f.png', name: 'Kiss', char: '' },
  { code: '1f490.png', name: '花束', char: '' },
  { code: '1f491.png', name: '爱心', char: '' },
  { code: '1f492.png', name: '婚礼', char: '' },
  { code: '1f495.png', name: '爱心', char: '' },
  { code: '1f496.png', name: '爱心', char: '' },
  { code: '1f497.png', name: '爱心', char: '' },
  { code: '1f498.png', name: '爱心', char: '' },
  { code: '1f49b.png', name: '黄心', char: '' },
  { code: '1f49a.png', name: '绿心', char: '' },
  { code: '1f499.png', name: '蓝心', char: '' },
  { code: '1f49c.png', name: '紫心', char: '' },
  // 手势
  { code: '1f91d.png', name: '握手', char: '' },
  { code: '1f91e.png', name: '捏', char: '' },
  { code: '1f91f.png', name: '祈祷', char: '' },
  { code: '1f918.png', name: '摇滚', char: '' },
  { code: '1f919.png', name: '捏', char: '' },
  { code: '1f91a.png', name: '强壮', char: '' },
  { code: '1f91b.png', name: 'OK', char: '' },
  { code: '1f91c.png', name: '点赞', char: '' },
  { code: '1f440.png', name: '眼睛', char: '' },
  { code: '1f442.png', name: '耳朵', char: '' },
  { code: '1f443.png', name: '鼻子', char: '' },
  { code: '1f444.png', name: '嘴巴', char: '' },
  { code: '1f445.png', name: '舌头', char: '' },
  // 其他常用
  { code: '1f004.png', name: '麻将', char: '' },
  { code: '1f0cf.png', name: '扑克', char: '' },
  { code: '1f3b4.png', name: '扑克', char: '' },
  { code: '1f3b2.png', name: '骰子', char: '' },
  { code: '1f3af.png', name: '靶心', char: '' },
  { code: '1f3c3.png', name: '跑步', char: '' },
  { code: '1f3c4.png', name: '走路', char: '' },
  { code: '1f3ca.png', name: '游泳', char: '' },
  { code: '26bd.png', name: '足球', char: '' },
  { code: '26be.png', name: '棒球', char: '' },
  { code: '1f3c0.png', name: '篮球', char: '' },
  { code: '1f3c8.png', name: '橄榄球', char: '' },
  { code: '1f3be.png', name: '网球', char: '' },
  { code: '1f3bf.png', name: '排球', char: '' },
  { code: '1f3b9.png', name: '象棋', char: '' },
  { code: '1f3b7.png', name: '萨克斯', char: '' },
  { code: '1f3ba.png', name: '小号', char: '' },
  { code: '1f3bb.png', name: '小提琴', char: '' },
  { code: '1f3bc.png', name: '音乐', char: '' },
  { code: '1f3b5.png', name: '音乐', char: '' }
].map((emoji) => ({ ...emoji, char: codeToChar(emoji.code) }))

// 获取表情图片 URL
const getEmojiUrl = (code: string) => {
  return `/emoji/${code}`
}

// 处理表情选择
const handleSelectEmoji = (event: MouseEvent) => {
  const target = event.target as HTMLElement
  const emojiItem = target.closest('.emoji-item') as HTMLElement

  if (emojiItem) {
    const code = emojiItem.dataset.code
    if (code) {
      const emoji = allEmojis.find((e) => e.code === code)
      if (emoji) {
        emit('select', { i: emoji.char, code })
      }
    }
  }
}
</script>

<style lang="scss" scoped>
.local-emoji-picker {
  display: flex;
  flex-direction: column;
  width: 320px;
  height: 400px;
  overflow: hidden;
  background: var(--color-bg-2, #fff);
  border-radius: 8px;
}

.emoji-grid {
  display: grid;
  flex: 1;
  grid-template-columns: repeat(8, 1fr);
  gap: 4px;
  align-content: start;
  padding: 8px;
  overflow-y: auto;

  &::-webkit-scrollbar {
    width: 6px;
  }

  &::-webkit-scrollbar-thumb {
    background: var(--color-text-4, #c0c4cc);
    border-radius: 3px;
  }
}

.emoji-item {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  cursor: pointer;
  border-radius: 4px;
  transition: background 0.2s;

  &:hover {
    background: var(--color-fill-2, #e5e6e8);
  }

  img {
    width: 24px;
    height: 24px;
    object-fit: contain;
  }
}
</style>
