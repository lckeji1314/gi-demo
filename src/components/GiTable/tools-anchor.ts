/**
 * GiFilterBar 里预留的工具栏挂载点 id。
 *
 * GiTable 的图标工具组（斑马纹/刷新/全屏/边框/尺寸/列设置）默认渲染在表格自己的头部，
 * 但页面上若存在 GiFilterBar，则 Teleport 到筛选栏的这个锚点里，
 * 与「搜索 / 重置」按钮同排显示，避免表格上方再多出一条独立的工具行。
 */
export const TABLE_TOOLS_ANCHOR_ID = 'gi-table-tools-anchor'
