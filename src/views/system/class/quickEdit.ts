import type { ClassQuickUpdateItem, LcStudtClassItem } from '@/apis/system/class'

export type QuickEditField = 'name' | 'price' | 'status'
export type QuickEditValues = { name: string, price: string, status: 0 | 1 }
export type QuickEditErrors = Partial<Record<QuickEditField, string>>

export interface ClassQuickDraft {
  cid: number
  original: QuickEditValues
  values: QuickEditValues
}

export function createQuickDraft(record: LcStudtClassItem): ClassQuickDraft {
  const original: QuickEditValues = {
    name: record.name,
    price: String(record.price),
    status: Number(record.status) === 1 ? 1 : 0
  }
  return { cid: record.cid, original, values: { ...original } }
}

/** Only changed fields are submitted; unrelated product settings stay on the server. */
export function getQuickPatch(draft: ClassQuickDraft): ClassQuickUpdateItem {
  const patch: ClassQuickUpdateItem = { cid: draft.cid }
  if (draft.values.name !== draft.original.name) patch.name = draft.values.name.trim()
  if (draft.values.price !== draft.original.price) patch.price = draft.values.price.trim()
  if (draft.values.status !== draft.original.status) patch.status = draft.values.status
  return patch
}

export function hasQuickChanges(draft: ClassQuickDraft): boolean {
  return Object.keys(getQuickPatch(draft)).length > 1
}

export function validateQuickPatch(patch: Omit<ClassQuickUpdateItem, 'cid'>): QuickEditErrors {
  const errors: QuickEditErrors = {}
  if (patch.name !== undefined) {
    if (!patch.name.trim()) errors.name = '请输入商品名称'
    else if ([...patch.name.trim()].length > 255) errors.name = '商品名称不能超过 255 个字符'
  }
  if (patch.price !== undefined) {
    const price = patch.price.trim()
    if (!/^\d+(?:\.\d+)?$/.test(price) || !Number.isFinite(Number(price))) {
      errors.price = '请输入大于或等于 0 的价格'
    } else if (price.length > 64) {
      errors.price = '价格最多 64 个字符'
    }
  }
  if (patch.status !== undefined && patch.status !== 0 && patch.status !== 1) errors.status = '请选择上架或下架'
  return errors
}
