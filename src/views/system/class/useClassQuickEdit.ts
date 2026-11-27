import type { Ref } from 'vue'
import type { ClassQuickDraft, QuickEditField, QuickEditValues } from './quickEdit'
import type { ClassQuickUpdateItem, LcStudtClassItem } from '@/apis/system/class'
import { Message } from '@arco-design/web-vue'
import { computed, reactive, ref } from 'vue'
import { classAPI } from '@/apis/system/class'
import { createQuickDraft, getQuickPatch, hasQuickChanges, validateQuickPatch } from './quickEdit'

export function useClassQuickEdit(rows: Ref<LcStudtClassItem[]>, selectedKeys: Ref<(string | number)[]>, refresh: () => Promise<void>) {
  const quickEditing = ref(false)
  const quickSaving = ref(false)
  const drafts = reactive<Record<number, ClassQuickDraft>>({})
  const dirtyDrafts = computed(() => Object.values(drafts).filter(hasQuickChanges))
  const dirtyCount = computed(() => dirtyDrafts.value.length)
  const selectedDirtyCount = computed(() => dirtyDrafts.value.filter((draft) => selectedKeys.value.map(Number).includes(draft.cid)).length)
  const selectedRows = computed(() => rows.value.filter((row) => selectedKeys.value.map(Number).includes(row.cid)))
  const quickErrors = computed(() => Object.fromEntries(Object.values(drafts).map((draft) => [draft.cid, validateQuickPatch(getQuickPatch(draft))])))

  function quickValue<K extends QuickEditField>(record: LcStudtClassItem, field: K): QuickEditValues[K] {
    return (drafts[record.cid] ?? createQuickDraft(record)).values[field]
  }

  function setQuickValue<K extends QuickEditField>(record: LcStudtClassItem, field: K, value: QuickEditValues[K]) {
    if (quickSaving.value) return
    const draft = drafts[record.cid] ?? (drafts[record.cid] = createQuickDraft(record))
    draft.values[field] = value
  }

  function rowIsDirty(cid: number) {
    return !!drafts[cid] && hasQuickChanges(drafts[cid])
  }

  function resetQuickRow(cid: number) {
    if (!quickSaving.value) delete drafts[cid]
  }

  function discardQuickChanges() {
    if (quickSaving.value) return
    Object.keys(drafts).forEach((cid) => delete drafts[Number(cid)])
  }

  function applyQuickBatch(values: Omit<ClassQuickUpdateItem, 'cid'>) {
    if (quickSaving.value || !selectedRows.value.length) return
    for (const row of selectedRows.value) {
      const draft = drafts[row.cid] ?? (drafts[row.cid] = createQuickDraft(row))
      Object.assign(draft.values, values)
    }
    Message.success(`已填入 ${selectedRows.value.length} 项，请检查后保存`)
  }

  async function saveQuickChanges(ids?: number[]) {
    if (quickSaving.value) return
    const targets = dirtyDrafts.value.filter((draft) => !ids || ids.includes(draft.cid))
    if (!targets.length) return
    if (targets.length > 200) {
      Message.warning('单次最多保存 200 项，请勾选部分商品后保存')
      return
    }
    const invalid = targets.find((draft) => Object.keys(quickErrors.value[draft.cid]).length)
    if (invalid) {
      Message.warning(`商品 CID ${invalid.cid}：${Object.values(quickErrors.value[invalid.cid])[0]}`)
      return
    }
    const patches = targets.map(getQuickPatch)
    quickSaving.value = true
    try {
      await classAPI.quickUpdate(patches)
      for (const patch of patches) {
        const row = rows.value.find((item) => item.cid === patch.cid)
        if (row) Object.assign(row, patch)
        delete drafts[patch.cid]
      }
      Message.success(`已保存 ${patches.length} 项商品`)
      await refresh()
    } catch {
      // The HTTP client displays the server error. Keep drafts available for retry.
    } finally {
      quickSaving.value = false
    }
  }

  return {
    quickEditing,
    quickSaving,
    dirtyCount,
    selectedDirtyCount,
    selectedRows,
    quickErrors,
    quickValue,
    setQuickValue,
    rowIsDirty,
    resetQuickRow,
    discardQuickChanges,
    applyQuickBatch,
    saveQuickChanges
  }
}
