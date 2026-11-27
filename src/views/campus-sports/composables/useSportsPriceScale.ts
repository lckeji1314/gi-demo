import { computed, ref } from 'vue'
import { getDictData } from '@/apis/system/dict'

const DEFAULT_PRICE_SCALE = 2
const priceScale = ref(DEFAULT_PRICE_SCALE)
let loadingPromise: Promise<void> | null = null

const normalizeScale = (value: unknown) => {
  const scale = Number(value)
  if (!Number.isFinite(scale) || scale <= 0) return DEFAULT_PRICE_SCALE
  return Math.min(6, Math.floor(scale))
}

const loadSportsPriceScale = async () => {
  if (loadingPromise) return loadingPromise

  loadingPromise = (async () => {
    try {
      const res = await getDictData()
      const data = (res as any).data || res || {}
      const item = data.jg_price_scale?.[0]
      priceScale.value = normalizeScale(item?.value)
    } catch {
      priceScale.value = DEFAULT_PRICE_SCALE
    } finally {
      loadingPromise = null
    }
  })()

  return loadingPromise
}

export function useSportsPriceScale() {
  loadSportsPriceScale()

  const formatSportsPrice = (value: unknown) => {
    const amount = Number(value)
    if (!Number.isFinite(amount)) return (0).toFixed(priceScale.value)
    return amount.toFixed(priceScale.value)
  }

  return {
    priceScale: computed(() => priceScale.value),
    formatSportsPrice,
    loadSportsPriceScale
  }
}
