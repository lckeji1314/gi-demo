// Simple in-memory cache for grade records (id -> record)
const map: Map<string, any> = new Map()

export function setMany(records: any[]) {
  if (!Array.isArray(records)) return
  for (const r of records) {
    if (r && (r.id !== undefined && r.id !== null)) {
      map.set(String(r.id), r)
    }
  }
}

export function get(id: string | number) {
  if (id === undefined || id === null) return undefined
  return map.get(String(id))
}

export function setOne(id: string | number, rec: any) {
  if (id === undefined || id === null) return
  map.set(String(id), rec)
}

export function clear() {
  map.clear()
}

export default { setMany, get, setOne, clear }
