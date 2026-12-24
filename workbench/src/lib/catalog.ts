// 產品資料庫（模組三 Phase 5）的純函式：比對 Go 端與 Python 唯讀檢視表讀到的同一筆品項。
// 只做字串與集合相等比對，不重算任何營養數值（workbench/CLAUDE.md）。
import type { CatalogItem } from '@/api/client'
import { NUTRIENT_KEYS } from '@/lib/coldstart'
import { nutrientText } from '@/lib/text'

const sameOpt = (a: string | undefined, b: string | undefined) => (a ?? '') === (b ?? '')

const sameAliases = (a: readonly string[], b: readonly string[]) => {
  if (a.length !== b.length) return false
  const sa = [...a].sort()
  const sb = [...b].sort()
  return sa.every((v, i) => v === sb[i])
}

/**
 * 比較 Go 與 Python 讀到的同一個品項；回傳有差異的欄位中文名稱（空陣列表示兩邊完全一致）。
 * 別名只比對集合（順序依查詢排序可能不同）；營養素與每份量以十進位字串逐欄比對，區分缺值與 "0"。
 */
export function catalogDiff(goItem: CatalogItem, pyItem: CatalogItem): string[] {
  const diffs: string[] = []
  if (goItem.kind !== pyItem.kind) diffs.push('種類')
  if (goItem.id !== pyItem.id) diffs.push('品項編號')
  if (goItem.name !== pyItem.name) diffs.push('品名')
  if (!sameOpt(goItem.name_en, pyItem.name_en)) diffs.push('英文名')
  if (!sameOpt(goItem.brand, pyItem.brand)) diffs.push('品牌')
  if (!sameOpt(goItem.category, pyItem.category)) diffs.push('分類')
  if (!sameOpt(goItem.data_category, pyItem.data_category)) diffs.push('資料類別')
  if (!sameOpt(goItem.gtin, pyItem.gtin)) diffs.push('條碼（GTIN）')
  if (goItem.unit !== pyItem.unit) diffs.push('單位')
  if (!sameOpt(goItem.serving_size, pyItem.serving_size)) diffs.push('每份量')
  if (!sameOpt(goItem.refuse_rate, pyItem.refuse_rate)) diffs.push('廢棄率')
  if (!sameOpt(goItem.per_100_source, pyItem.per_100_source)) diffs.push('每 100 來源')
  for (const key of NUTRIENT_KEYS) {
    if (!sameOpt(goItem.per_100[key], pyItem.per_100[key])) {
      diffs.push(`每 100 ${nutrientText(key)}`)
    }
  }
  if (!sameAliases(goItem.aliases, pyItem.aliases)) diffs.push('別名')
  return diffs
}
