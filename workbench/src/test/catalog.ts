// 測試用的產品資料庫（模組三 Phase 5）假後端（MSW）；沿用 coldstart.loggedIn 與 dbDown。
import { http, HttpResponse, type JsonBodyType } from 'msw'

import type { CatalogItem, CatalogItemKind, PythonCatalogItemResponse } from '@/api/client'
import { coldstart } from '@/test/coldstart'

const DEFAULT_ITEMS: CatalogItem[] = [
  {
    kind: 'product',
    id: '00000000-0000-4000-8000-000000000002',
    name: '原味優酪乳',
    brand: '示範牌',
    gtin: '00000000000024',
    unit: 'ml',
    serving_size: '200',
    per_100: {
      energy_kcal: '68',
      protein_g: '3',
      fat_g: '2.5',
      saturated_fat_g: '1.6',
      trans_fat_g: '0',
      carbohydrate_g: '8.4',
      sugar_g: '7.9',
      sodium_mg: '45',
    },
    per_100_source: 'label',
    aliases: ['優酪乳'],
    manual_aliases: ['優酪乳'],
  },
  {
    kind: 'food',
    id: '00000000-0000-4000-9000-000000000003',
    name: '香蕉',
    name_en: 'Banana',
    category: '水果類',
    data_category: 'sample_basic',
    unit: 'g',
    refuse_rate: '38',
    per_100: {
      energy_kcal: '85',
      protein_g: '1.5',
      fat_g: '0.1',
      carbohydrate_g: '22.1',
      sugar_g: '15.6',
      sodium_mg: '1',
    },
    per_100_source: 'fda_tw',
    aliases: ['芎蕉'],
    manual_aliases: [],
  },
]

const normalize = (s: string) =>
  s
    .normalize('NFKC')
    .replace(/\s+/g, '')
    .replace(/[A-Z]/g, (c) => c.toLowerCase())

interface CatalogMockState {
  items: CatalogItem[]
  /** 自訂 /python 回傳（測試差異或錯誤用）；null 表示預設直接回傳與 Go 相同的品項 */
  pythonOverride: ((kind: CatalogItemKind, id: string) => HttpResponse<JsonBodyType>) | null
}

export const catalogMock: CatalogMockState = {
  items: [],
  pythonOverride: null,
}

export function resetCatalog() {
  catalogMock.items = DEFAULT_ITEMS.map((i) => ({
    ...i,
    per_100: { ...i.per_100 },
    aliases: [...i.aliases],
    manual_aliases: [...(i.manual_aliases ?? [])],
  }))
  catalogMock.pythonOverride = null
}

resetCatalog()

function guardAuth() {
  if (coldstart.dbDown) {
    return HttpResponse.json({ code: 'DB_UNAVAILABLE', message: '資料庫未連線' }, { status: 503 })
  }
  if (!coldstart.loggedIn) {
    return HttpResponse.json({ code: 'UNAUTHORIZED', message: '請先登入' }, { status: 401 })
  }
  return null
}

export const catalogHandlers = [
  http.get('*/workbench/v1/catalog/items', ({ request }) => {
    const err = guardAuth()
    if (err) return err
    const url = new URL(request.url)
    const q = (url.searchParams.get('q') ?? '').trim()
    const kind = url.searchParams.get('kind')
    const limit = Number(url.searchParams.get('limit') ?? 50)
    const normQ = normalize(q)
    const matched = catalogMock.items.filter((it) => {
      if (kind && it.kind !== kind) return false
      if (!q) return true
      const fields = [
        it.name,
        it.name_en ?? '',
        it.brand ?? '',
        it.category ?? '',
        it.gtin ?? '',
        ...it.aliases,
      ]
      return fields.some(
        (f) => f.toLowerCase().includes(q.toLowerCase()) || (normQ && normalize(f).includes(normQ)),
      )
    })
    return HttpResponse.json({ items: matched.slice(0, limit), total: matched.length })
  }),

  http.get('*/workbench/v1/catalog/items/:kind/:id/python', ({ params }) => {
    const err = guardAuth()
    if (err) return err
    const kind = params.kind as CatalogItemKind
    const id = String(params.id)
    if (catalogMock.pythonOverride) return catalogMock.pythonOverride(kind, id)
    const found = catalogMock.items.find((i) => i.kind === kind && i.id === id)
    let body: PythonCatalogItemResponse = { found: false }
    if (found) {
      const pyItem: CatalogItem = { ...found, aliases: [...found.aliases].sort() }
      delete pyItem.manual_aliases
      body = { found: true, item: pyItem }
    }
    return HttpResponse.json(body)
  }),

  http.get('*/workbench/v1/catalog/items/:kind/:id', ({ params }) => {
    const err = guardAuth()
    if (err) return err
    const found = catalogMock.items.find((i) => i.kind === params.kind && i.id === params.id)
    if (!found) {
      return HttpResponse.json({ code: 'NOT_FOUND', message: '找不到品項' }, { status: 404 })
    }
    return HttpResponse.json(found)
  }),

  http.post('*/workbench/v1/catalog/items/:kind/:id/aliases', async ({ params, request }) => {
    const err = guardAuth()
    if (err) return err
    const found = catalogMock.items.find((i) => i.kind === params.kind && i.id === params.id)
    if (!found) {
      return HttpResponse.json({ code: 'NOT_FOUND', message: '找不到品項' }, { status: 404 })
    }
    const body = (await request.json()) as { alias?: string }
    const alias = (body.alias ?? '').trim()
    const norm = normalize(alias)
    if (!alias || !norm) {
      return HttpResponse.json(
        { code: 'INVALID_ALIAS', message: '別名不可為空', field: 'alias' },
        { status: 400 },
      )
    }
    if (found.aliases.some((a) => normalize(a) === norm)) {
      return HttpResponse.json(
        { code: 'ALIAS_EXISTS', message: '這個品項已經有相同的別名', field: 'alias' },
        { status: 409 },
      )
    }
    found.aliases = [...found.aliases, alias]
    found.manual_aliases = [...(found.manual_aliases ?? []), alias]
    return HttpResponse.json(found, { status: 201 })
  }),

  http.delete('*/workbench/v1/catalog/items/:kind/:id/aliases', ({ params, request }) => {
    const err = guardAuth()
    if (err) return err
    const found = catalogMock.items.find((i) => i.kind === params.kind && i.id === params.id)
    if (!found) {
      return HttpResponse.json({ code: 'NOT_FOUND', message: '找不到品項' }, { status: 404 })
    }
    const raw = (new URL(request.url).searchParams.get('alias') ?? '').trim()
    const norm = normalize(raw)
    if (!norm) {
      return HttpResponse.json(
        { code: 'INVALID_ALIAS', message: '別名不可為空', field: 'alias' },
        { status: 400 },
      )
    }
    const target = found.aliases.find((a) => normalize(a) === norm)
    if (!target) {
      return HttpResponse.json(
        { code: 'ALIAS_NOT_FOUND', message: '找不到這個別名', field: 'alias' },
        { status: 404 },
      )
    }
    const manuals = found.manual_aliases ?? []
    if (!manuals.some((a) => normalize(a) === norm)) {
      return HttpResponse.json(
        { code: 'ALIAS_NOT_MANUAL', message: '食藥署匯入的俗名別名不可刪除', field: 'alias' },
        { status: 409 },
      )
    }
    found.aliases = found.aliases.filter((a) => normalize(a) !== norm)
    found.manual_aliases = manuals.filter((a) => normalize(a) !== norm)
    return HttpResponse.json(found)
  }),
]
