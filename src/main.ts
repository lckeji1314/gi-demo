import { Card, Drawer, Modal } from '@arco-design/web-vue'
import { createApp } from 'vue'

// 状态管理
import pinia from '@/stores'
import App from './App.vue'
// 自定义指令
import directives from './directives'

import router from './router'

// 导入 Arco Design 主题和自定义样式
import '@arco-themes/vue-gi-demo/css/arco.css'
import '@/styles/arco-ui/index.less'

// 自定义过渡动画
import '@/styles/css/transition.css'

// 导入全局scss主文件
import '@/styles/index.scss'

// 支持SVG
import 'virtual:svg-icons-register'

// 对特定组件进行默认配置
Card.props.bordered = false

const app = createApp(App)
Modal._context = app._context
Drawer._context = app._context

app.use(router)
app.use(pinia)
app.use(directives)

app.mount('#app')
