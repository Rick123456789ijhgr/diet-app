import { describe, expect, it } from 'vitest'

import type { CatalogItem } from '@/api/client'
import { catalogDiff } from '@/lib/catalog'

const banana: CatalogItem = {
  kind: 'food',
  id: '00000000-0000-4000-9000-000000000003',
  name: '香蕉',
  category: '水果類',
  unit: 'g',
  per_100: {
    energy_kcal: '85',
    protein_g: '1.5',
    fat_g: '0.1',
    carbohydrate_g: '22.1',
    sugar_g: '15.6',
    sodium_mg: '1',
  },
  per_100_source: 'fda_tw',
  aliases: ['芎蕉', '大蕉'],
}

describe('catalogDiff', () => {
  it('兩邊一致且別名順序不同時回傳空陣列', () => {
    const py: CatalogItem = { ...banana, aliases: ['大蕉', '芎蕉'] }
    expect(catalogDiff(banana, py)).toEqual([])
  })

  it('缺值（undefined）與 "0" 視為不同，並列出所有差異欄位', () => {
    const py: CatalogItem = {
      ...banana,
      name_en: 'Banana',
      data_category: 'sample_average',
      refuse_rate: '38',
      per_100: { ...banana.per_100, energy_kcal: '86', trans_fat_g: '0' },
      aliases: ['芎蕉'],
    }
    expect(catalogDiff(banana, py)).toEqual([
      '英文名',
      '資料類別',
      '廢棄率',
      '每 100 熱量',
      '每 100 反式脂肪',
      '別名',
    ])
  })
})
