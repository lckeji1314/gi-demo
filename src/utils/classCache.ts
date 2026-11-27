const map: Map<string, any> = new Map()

export function setMany(records: any[]) {
  if (!Array.isArray(records)) return
  for (const r of records) {
    if (r && (r.cid !== undefined && r.cid !== null)) {
      map.set(String(r.cid), r)
    }
  }
}

export function get(cid: string | number | null | undefined) {
  if (cid === undefined || cid === null) return undefined
  return map.get(String(cid))
}

export function setOne(cid: string | number, rec: any) {
  if (cid === undefined || cid === null) return
  map.set(String(cid), rec)
}

export function clear() {
  map.clear()
}

export default { setMany, get, setOne, clear }
