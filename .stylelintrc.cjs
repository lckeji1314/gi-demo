// @ts-check
'use strict'

/** @type {import('stylelint').Config} */
module.exports = {
  extends: [
    'stylelint-config-standard',
    'stylelint-config-standard-scss',
    'stylelint-config-recommended-vue',
    'stylelint-config-recess-order'
  ],
  plugins: ['stylelint-scss'],
  rules: {
    // 允许 SCSS 特有语法
    'scss/at-rule-no-unknown': true,
    'at-rule-no-unknown': null,
    // 允许 Vue scoped :deep() / :global() / :slotted()
    'selector-pseudo-class-no-unknown': [true, {
      ignorePseudoClasses: ['deep', 'global', 'slotted', 'local']
    }],
    // 允许 Vue v-bind() in CSS
    'function-no-unknown': [true, {
      ignoreFunctions: ['v-bind']
    }],
    // 关闭与项目现有代码冲突的风格规则
    'no-empty-source': null,
    'scss/no-global-function-names': null,
    // 项目使用 gi_underscore 命名惯例，关闭 kebab-case 强制
    'selector-class-pattern': null,
    'keyframes-name-pattern': null,
    // 允许单行多声明（项目大量使用）
    'declaration-block-single-line-max-declarations': null,
    // 允许重复选择器（部分响应式写法需要）
    'no-duplicate-selectors': null,
    // 允许 break-word（旧浏览器兼容）
    'declaration-property-value-keyword-no-deprecated': null,
    // 关闭 SCSS 变量在 CSS 属性值中的误报
    'declaration-property-value-no-unknown': null,
    // 关闭 no-descending-specificity（项目大量 :deep 嵌套会触发）
    'no-descending-specificity': null,
    // 关闭 font-family 缺少通用字体族的警告
    'font-family-no-missing-generic-family-keyword': null,
    // color-no-hex 只对新增的语义色场景有意义，但存量代码太多且包含 SVG 图标
    // 暂时关闭，待存量清理完毕后再开启
    'color-no-hex': null
  },
  overrides: [
    {
      files: ['**/*.vue'],
      customSyntax: 'postcss-html'
    },
    {
      files: ['**/*.scss'],
      customSyntax: 'postcss-scss'
    }
  ]
}
