import Table from './GiTable.vue'

export type * from './type'
// vue-tsc 对函数式 SFC 的 InstanceType 约束检查有误，用 any 绕过
export type TableInstance = InstanceType<any>
export { Table as GiTable }
