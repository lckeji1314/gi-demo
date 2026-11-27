import path from 'node:path'
import { fileURLToPath, URL } from 'node:url'
import vue from '@vitejs/plugin-vue'
import vueJsx from '@vitejs/plugin-vue-jsx'
import AutoImport from 'unplugin-auto-import/vite'
import IconsResolver from 'unplugin-icons/resolver'
import Icons from 'unplugin-icons/vite'
import { ArcoResolver } from 'unplugin-vue-components/resolvers'
import Components from 'unplugin-vue-components/vite'
import { defineConfig, loadEnv } from 'vite'
import vitePluginCompression from 'vite-plugin-compression'
import { viteMockServe } from 'vite-plugin-mock'
import { createSvgIconsPlugin } from 'vite-plugin-svg-icons'
import VueDevTools from 'vite-plugin-vue-devtools'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd()) as ImportMetaEnv
  const isDev = mode === 'development'
  const wsProxyTarget = env.VITE_WS_URL?.startsWith('http') ? env.VITE_WS_URL : env.VITE_API_BASE_URL
  const wsProxyOrigin = wsProxyTarget?.replace(/^ws:/, 'http:').replace(/^wss:/, 'https:').replace(/\/$/, '')

  return {
    // 开发或生产环境服务的公共基础路径
    base: env.VITE_BASE,
    // 路径别名
    resolve: {
      alias: {
        '~': fileURLToPath(new URL('./', import.meta.url)),
        '@': fileURLToPath(new URL('./src', import.meta.url))
      },
      // 确保正确解析模块
      dedupe: ['vue', '@arco-design/web-vue']
    },
    // 依赖优化配置
    optimizeDeps: {
      include: ['@arco-design/color']
    },
    // 引入sass全局样式变量
    css: {
      preprocessorMaxWorkers: 0,
      preprocessorOptions: {
        scss: {
          additionalData: `@use "@/styles/var.scss" as *;`
        }
      }
    },
    server: {
      // 服务启动时是否自动打开浏览器
      open: false,
      // 本地跨域代理 -> 代理到服务器的接口地址
      proxy: {
        '/api': {
          target: env.VITE_API_BASE_URL,
          changeOrigin: true,
          secure: false
        },
        '/ws': {
          target: wsProxyTarget,
          changeOrigin: true,
          ws: true,
          // 宝塔后端启用了严格 Origin 校验。开发代理将请求转发到远程主机时，
          // 使用目标地址作为 Origin，避免后端把 localhost:5173 判为跨站 WS。
          headers: wsProxyOrigin && !wsProxyOrigin.startsWith('/')
            ? { Origin: wsProxyOrigin }
            : undefined
        },
        '/uploads': {
          target: env.VITE_API_BASE_URL,
          changeOrigin: true,
          secure: false
        }
      }
    },
    plugins: [
      vue(),
      vueJsx(),
      isDev && VueDevTools(),
      AutoImport({
        // 自动导入vue相关函数，如: ref、reactive、toRef等
        imports: ['vue', 'vue-router', {
          // vue 3.5.x
          vue: ['useTemplateRef', 'onWatcherCleanup', 'useId']
        }],
        dts: 'src/auto-import.d.ts'
      }),
      Components({
        // 指定组件位置，默认是 src/components 自动导入自定义组件
        dirs: ['src/components/Gi*'],
        extensions: ['vue', 'tsx'],
        // 配置文件生成位置
        dts: 'src/components.d.ts',
        // Arco Design Vue 按需导入配置（使用官方推荐的 ArcoResolver）
        resolvers: [
          // Iconify 图标按需导入（必须放在 ArcoResolver 前：
          // ArcoResolver 开启 resolveIcons 后会贪婪匹配所有 Icon* 组件名）
          IconsResolver({
            prefix: 'icon',
            enabledCollections: ['icon-park-outline']
          }),
          ArcoResolver({
            sideEffect: false,
            // 模板中的 <IconXxx /> / <icon-xxx /> 编译期按需从 es/icon 导入，
            // 替代原先 main.ts 里全量 app.use(ArcoVueIcon)
            resolveIcons: true
          })
        ]
      }),
      // Iconify 图标插件配置
      Icons({
        compiler: 'vue3',
        autoInstall: true,
        defaultClass: 'iconify-icon',
        defaultStyle: 'vertical-align: middle;'
      }),
      createSvgIconsPlugin({
        // 指定需要缓存的图标文件夹
        iconDirs: [path.resolve(process.cwd(), 'src/icons')],
        // 指定symbolId格式
        symbolId: 'icon-[dir]-[name]'
      }),
      viteMockServe({
        mockPath: 'mock', // 目录位置
        logger: true, //  是否在控制台显示请求日志
        supportTs: true, // 是否读取ts文件模块
        localEnabled: isDev, // 设置是否启用本地mock文件
        prodEnabled: false, // 设置打包是否启用mock功能
        // 这样可以控制关闭mock的时候不让mock打包到最终代码内
        injectCode: `
          import { setupProdMockServer } from '../mock/index';
          setupProdMockServer();
        `
      }),
      // Gzip 压缩配置
      vitePluginCompression({
        verbose: true, // 是否在控制台输出压缩结果
        disable: false, // 是否禁用压缩
        deleteOriginFile: false, // 压缩后是否删除原文件
        threshold: 10240, // 压缩阈值，单位：字节，超过此大小的文件才会被压缩（10KB）
        algorithm: 'gzip', // 压缩算法，可选 'gzip' | 'brotliCompress' | 'deflate' | 'deflateRaw'
        ext: '.gz', // 压缩文件扩展名
        filter: /\.(js|mjs|json|css|html|svg|ico|eot|otf|ttf|ttc|woff|woff2)$/i // 需要压缩的文件类型
      })
    ].filter(Boolean),
    // 构建
    build: {
      chunkSizeWarningLimit: 10000,
      rollupOptions: {
        output: {
          manualChunks(id) {
            // 将每个 iconify 图标集拆分为独立 chunk
            const iconMatch = id.match(/@iconify-json\/([^/]+)\/icons\.json/)
            if (iconMatch) {
              return `iconify-${iconMatch[1]}`
            }

            // 仅处理 node_modules 中的第三方依赖
            if (id.includes('node_modules')) {
              // echarts + zrender 体积最大，单独拆包（懒加载页面才会请求）
              if (/[\\/]node_modules[\\/](echarts|zrender|vue-echarts)[\\/]/.test(id)) {
                return 'echarts'
              }
              // xlsx 已是动态 import，这里确保它独立成块
              if (/[\\/]node_modules[\\/]xlsx[\\/]/.test(id)) {
                return 'xlsx'
              }
              // codemirror 代码编辑器系列
              if (/[\\/]node_modules[\\/](@codemirror|codemirror|vue-codemirror6|@lezer)[\\/]/.test(id)) {
                return 'codemirror'
              }
              // 移动端组件库 vant 单独拆，避免与桌面端 arco 混在主包
              if (/[\\/]node_modules[\\/]vant[\\/]/.test(id)) {
                return 'vant'
              }
              // Vue 核心运行时（vue / router / pinia）作为基础公共块
              if (/[\\/]node_modules[\\/](@vue|vue|vue-router|pinia|@vueuse)[\\/]/.test(id)) {
                return 'vue-vendor'
              }
            }
          }
        }
      }
    },
    // 生产环境优化
    esbuild:
      isDev
        ? undefined
        : {
            pure: ['console.log'],
            drop: ['debugger'],
            legalComments: 'none'
          }
  }
})
