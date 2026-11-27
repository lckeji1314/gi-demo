import type { App } from 'vue'
import hasPerm from './hasPerm'
import hasRole from './hasRole'
import mobileTabs from './mobileTabs'
import throttleClick from './throttleClick'

export default {
  install(Vue: App) {
    Vue.directive('hasPerm', hasPerm)
    Vue.directive('hasRole', hasRole)
    Vue.directive('mobile-tabs', mobileTabs)
    Vue.directive('throttleClick', throttleClick)
  }
}
