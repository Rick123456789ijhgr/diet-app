// 模組三「產品資料庫」頁面（Phase 5）：搜尋品項、檢視每 100 營養值與缺值、新增手動別名、
// 並排顯示 Python（FoodCatalog.get）經唯讀檢視表讀到的結果，確認兩邊一致。
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, CheckCircle2, Plus, RefreshCw, Search, X, XCircle } from 'lucide-react'
import { useState } from 'react'

import {
  api,
  type CatalogItem,
  type CatalogItemKind,
  type PythonCatalogItemResponse,
  unwrap,
} from '@/api/client'
import { ColdstartError, TextInput } from '@/components/coldstart/common'
import { EmptyState, PageHeader, Section } from '@/components/layout/Workspace'
import { Badge, Button, Card, Segmented } from '@/components/ui/primitives'
import { CATALOG_KEY } from '@/hooks/useAuth'
import { useDebounced } from '@/hooks/useDebounced'
import { catalogDiff } from '@/lib/catalog'
import { NUTRIENT_KEYS, nutrientLabel, per100Label } from '@/lib/coldstart'
import { catalogKindText, foodDataCategoryText, per100SourceText, unitText } from '@/lib/text'

type KindFilter = 'all' | CatalogItemKind

const KIND_FILTERS: { value: KindFilter; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'product', label: '包裝產品' },
  { value: 'food', label: '食藥署食物' },
]

interface SelectedRef {
  kind: CatalogItemKind
  id: string
}

export function CatalogPage() {
  const [queryText, setQueryText] = useState('')
  const [kindFilter, setKindFilter] = useState<KindFilter>('all')
  const [selected, setSelected] = useState<SelectedRef | null>(null)
  const debouncedQuery = useDebounced(queryText.trim(), 150)

  const list = useQuery({
    queryKey: [CATALOG_KEY, 'search', kindFilter, debouncedQuery],
    queryFn: ({ signal }) =>
      unwrap(
        api.GET('/workbench/v1/catalog/items', {
          params: {
            query: {
              q: debouncedQuery || undefined,
              kind: kindFilter === 'all' ? undefined : kindFilter,
              limit: 200,
            },
          },
          signal,
        }),
      ),
    placeholderData: keepPreviousData,
  })

  const detail = useQuery({
    queryKey: [CATALOG_KEY, 'item', selected?.kind, selected?.id],
    enabled: selected !== null,
    queryFn: ({ signal }) =>
      unwrap(
        api.GET('/workbench/v1/catalog/items/{kind}/{item_id}', {
          params: { path: { kind: selected!.kind, item_id: selected!.id } },
          signal,
        }),
      ),
  })

  const pythonView = useQuery({
    queryKey: [CATALOG_KEY, 'python', selected?.kind, selected?.id],
    enabled: selected !== null,
    retry: false,
    queryFn: ({ signal }) =>
      unwrap(
        api.GET('/workbench/v1/catalog/items/{kind}/{item_id}/python', {
          params: { path: { kind: selected!.kind, item_id: selected!.id } },
          signal,
        }),
      ),
  })

  const selectedFromList =
    selected && list.data
      ? list.data.items.find((i) => i.kind === selected.kind && i.id === selected.id)
      : undefined
  const activeItem = detail.data ?? selectedFromList

  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader
        title="食物清單"
        description="搜尋包裝產品與食藥署食物，檢視每 100 營養值、缺值與別名，新增手動別名並核對 Python 唯讀檢視表的結果。"
      />
      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        <div className="grid grid-cols-1 gap-3 xl:grid-cols-[minmax(360px,1fr)_minmax(440px,1.2fr)]">
          <Section
            title="品項清單"
            hint="比對品名、品牌、條碼與別名（含正規化）；點選一列檢視詳情與 Python 對照。"
            aside={
              <Segmented
                label="品項種類篩選"
                value={kindFilter}
                onChange={setKindFilter}
                options={KIND_FILTERS}
              />
            }
          >
            <Card className="flex flex-col gap-3 p-3">
              <div className="flex items-center gap-2">
                <div className="relative flex-1">
                  <Search
                    className="text-muted pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2"
                    aria-hidden
                  />
                  <TextInput
                    aria-label="搜尋品項"
                    placeholder="搜尋品名、品牌、條碼或別名"
                    value={queryText}
                    onChange={(e) => setQueryText(e.target.value)}
                    className="pl-8"
                  />
                </div>
                {list.data && (
                  <span className="readout text-muted shrink-0 text-xs">
                    共 {list.data.total} 筆
                  </span>
                )}
              </div>

              {list.isError ? (
                <ColdstartError error={list.error} />
              ) : !list.data ? (
                <EmptyState>載入中…</EmptyState>
              ) : list.data.items.length === 0 ? (
                <EmptyState>沒有符合的品項。</EmptyState>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-sm" aria-label="食物清單">
                    <thead>
                      <tr className="text-muted border-card-border border-b text-left text-xs">
                        {['品名', '種類', '來源', '每 100 熱量', '別名'].map((c) => (
                          <th key={c} className="py-2 pr-3 font-medium">
                            {c}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody className={list.isPlaceholderData ? 'opacity-60' : undefined}>
                      {list.data.items.map((item) => {
                        const isSelected = selected?.kind === item.kind && selected?.id === item.id
                        return (
                          <tr
                            key={`${item.kind}:${item.id}`}
                            aria-selected={isSelected}
                            onClick={() => setSelected({ kind: item.kind, id: item.id })}
                            className={`border-card-border cursor-pointer border-b last:border-0 ${
                              isSelected ? 'bg-primary-soft' : 'hover:bg-hover'
                            }`}
                          >
                            <td className="py-2 pr-3">
                              <div className="font-medium">{item.name}</div>
                              {(item.brand || item.category || item.gtin) && (
                                <div className="text-muted text-xs">
                                  {item.brand ?? item.category ?? ''}
                                  {item.gtin && <span className="readout ml-1.5">{item.gtin}</span>}
                                </div>
                              )}
                            </td>
                            <td className="py-2 pr-3">
                              <Badge tone={item.kind === 'product' ? 'primary' : 'muted'}>
                                {catalogKindText(item.kind)}
                              </Badge>
                            </td>
                            <td className="py-2 pr-3 text-xs">
                              {item.per_100_source ? (
                                per100SourceText(item.per_100_source)
                              ) : (
                                <span className="text-muted">無標示</span>
                              )}
                            </td>
                            <td className="py-2 pr-3">
                              {item.per_100.energy_kcal !== undefined ? (
                                <span className="readout">{item.per_100.energy_kcal}</span>
                              ) : (
                                <span className="text-muted text-xs">缺值</span>
                              )}
                            </td>
                            <td className="readout text-muted py-2 pr-3 text-xs">
                              {item.aliases.length}
                            </td>
                          </tr>
                        )
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </Card>
          </Section>

          <Section
            title="品項詳情與 Python 對照"
            hint="左欄為 Go 主伺服器查詢結果，右欄為 Python 透過唯讀檢視表（ai_food_items_v1）讀回的內容。"
          >
            {!selected ? (
              <Card className="p-4">
                <EmptyState>請從左側清單選取一個品項檢視營養值與別名。</EmptyState>
              </Card>
            ) : detail.isError && !activeItem ? (
              <Card className="p-4">
                <ColdstartError error={detail.error} />
              </Card>
            ) : !activeItem ? (
              <Card className="p-4">
                <EmptyState>載入品項中…</EmptyState>
              </Card>
            ) : (
              <div className="flex flex-col gap-3">
                <ItemOverviewCard item={activeItem} />
                <NutritionCompareCard
                  goItem={activeItem}
                  pythonData={pythonView.data}
                  pythonError={pythonView.error}
                  pythonLoading={pythonView.isFetching}
                  onRefresh={() => void pythonView.refetch()}
                />
              </div>
            )}
          </Section>
        </div>
      </div>
    </div>
  )
}

function ItemOverviewCard({ item }: { item: CatalogItem }) {
  const [aliasInput, setAliasInput] = useState('')
  const client = useQueryClient()

  const addAlias = useMutation({
    mutationFn: (alias: string) =>
      unwrap(
        api.POST('/workbench/v1/catalog/items/{kind}/{item_id}/aliases', {
          params: { path: { kind: item.kind, item_id: item.id } },
          body: { alias },
        }),
      ),
    onSuccess: (updated) => {
      setAliasInput('')
      client.setQueryData([CATALOG_KEY, 'item', item.kind, item.id], updated)
      void client.invalidateQueries({ queryKey: [CATALOG_KEY, 'search'] })
      void client.invalidateQueries({ queryKey: [CATALOG_KEY, 'python', item.kind, item.id] })
    },
  })

  const deleteAlias = useMutation({
    mutationFn: (alias: string) =>
      unwrap(
        api.DELETE('/workbench/v1/catalog/items/{kind}/{item_id}/aliases', {
          params: { path: { kind: item.kind, item_id: item.id }, query: { alias } },
        }),
      ),
    onSuccess: (updated) => {
      client.setQueryData([CATALOG_KEY, 'item', item.kind, item.id], updated)
      void client.invalidateQueries({ queryKey: [CATALOG_KEY, 'search'] })
      void client.invalidateQueries({ queryKey: [CATALOG_KEY, 'python', item.kind, item.id] })
    },
  })

  const manualSet = new Set(item.manual_aliases ?? [])

  return (
    <Card className="flex flex-col gap-3 p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h3 className="text-base font-semibold">{item.name}</h3>
          {item.name_en && <div className="text-muted text-xs">{item.name_en}</div>}
          <div className="text-muted mt-0.5 flex flex-wrap items-center gap-2 text-xs">
            <span>{catalogKindText(item.kind)}</span>
            {item.brand && <span>品牌：{item.brand}</span>}
            {item.category && <span>分類：{item.category}</span>}
            {item.data_category && (
              <Badge tone={item.data_category === 'sample_average' ? 'warn' : 'muted'}>
                {foodDataCategoryText(item.data_category)}
              </Badge>
            )}
            {item.gtin && (
              <span>
                條碼：<span className="readout">{item.gtin}</span>
              </span>
            )}
            <span>
              基準單位：{unitText(item.unit)}
              {item.serving_size && (
                <>
                  （每份 <span className="readout">{item.serving_size}</span> {unitText(item.unit)}
                  ）
                </>
              )}
            </span>
            {item.refuse_rate !== undefined && (
              <span>
                廢棄率：<span className="readout">{item.refuse_rate}</span>%
              </span>
            )}
          </div>
        </div>
        <Badge tone={item.per_100_source ? 'primary' : 'warn'}>
          {item.per_100_source ? per100SourceText(item.per_100_source) : '無可用標示'}
        </Badge>
      </div>

      <div className="border-card-border border-t pt-3">
        <div className="mb-2 flex items-center justify-between">
          <span className="text-xs font-medium">品名別名</span>
          <span className="readout text-muted text-xs">{item.aliases.length} 筆</span>
        </div>
        {item.aliases.length === 0 ? (
          <p className="text-muted mb-2 text-xs">尚無別名。</p>
        ) : (
          <div className="mb-2.5 flex flex-wrap gap-1.5">
            {item.aliases.map((a) => {
              const isManual = manualSet.has(a)
              return (
                <Badge key={a} tone={isManual ? 'primary' : 'muted'}>
                  {a}
                  {isManual && (
                    <button
                      type="button"
                      aria-label={`刪除別名 ${a}`}
                      disabled={deleteAlias.isPending}
                      onClick={() => deleteAlias.mutate(a)}
                      className="hover:text-danger ml-0.5 inline-flex items-center rounded focus-visible:outline-none"
                    >
                      <X className="size-3" aria-hidden />
                    </button>
                  )}
                </Badge>
              )
            })}
          </div>
        )}
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            const trimmed = aliasInput.trim()
            if (!trimmed) return
            addAlias.mutate(trimmed)
          }}
        >
          <TextInput
            aria-label="新別名"
            placeholder="輸入俗名或簡稱，例如 白米飯"
            value={aliasInput}
            onChange={(e) => setAliasInput(e.target.value)}
            disabled={addAlias.isPending}
          />
          <Button
            type="submit"
            variant="primary"
            disabled={addAlias.isPending || !aliasInput.trim()}
          >
            <Plus className="size-4" aria-hidden />
            新增別名
          </Button>
        </form>
        {addAlias.error && <ColdstartError error={addAlias.error} className="mt-2" />}
        {deleteAlias.error && <ColdstartError error={deleteAlias.error} className="mt-2" />}
      </div>
    </Card>
  )
}

function NutritionCompareCard({
  goItem,
  pythonData,
  pythonError,
  pythonLoading,
  onRefresh,
}: {
  goItem: CatalogItem
  pythonData: PythonCatalogItemResponse | undefined
  pythonError: Error | null
  pythonLoading: boolean
  onRefresh: () => void
}) {
  const pyItem = pythonData?.found ? pythonData.item : undefined
  const diffs = pyItem ? catalogDiff(goItem, pyItem) : []

  return (
    <Card className="flex flex-col gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="text-sm font-medium">{per100Label(goItem.unit)}營養素</span>
          {pythonLoading ? (
            <Badge tone="muted">Python 對照中…</Badge>
          ) : pythonError ? (
            <Badge tone="warn">
              <AlertTriangle className="size-3.5" aria-hidden />
              無法讀取 Python
            </Badge>
          ) : pythonData && !pythonData.found ? (
            <Badge tone="warn">
              <AlertTriangle className="size-3.5" aria-hidden />
              Python 查無此品項
            </Badge>
          ) : pyItem && diffs.length === 0 ? (
            <Badge tone="ok">
              <CheckCircle2 className="size-3.5" aria-hidden />與 Python 一致
            </Badge>
          ) : pyItem ? (
            <Badge tone="danger">
              <XCircle className="size-3.5" aria-hidden />與 Python 有差異
            </Badge>
          ) : null}
        </div>
        <Button onClick={onRefresh} disabled={pythonLoading}>
          <RefreshCw className="size-3.5" aria-hidden />
          重新對照
        </Button>
      </div>

      {pythonError && <ColdstartError error={pythonError} />}

      {pyItem && diffs.length > 0 && (
        <div
          role="alert"
          className="border-danger/40 bg-danger-soft text-danger rounded-md border px-3 py-2 text-xs"
        >
          Go 與 Python 讀取結果不一致，差異欄位：{diffs.join('、')}。
        </div>
      )}

      <table className="w-full text-sm" aria-label="每 100 營養素與 Python 對照">
        <thead>
          <tr className="text-muted border-card-border border-b text-left text-xs">
            <th className="py-1.5 pr-3 font-medium">營養素</th>
            <th className="py-1.5 pr-3 font-medium">Go 端</th>
            <th className="py-1.5 font-medium">Python 唯讀檢視</th>
          </tr>
        </thead>
        <tbody>
          {NUTRIENT_KEYS.map((key) => {
            const goVal = goItem.per_100[key]
            const pyVal = pyItem?.per_100[key]
            const mismatch = pyItem !== undefined && (goVal ?? '') !== (pyVal ?? '')
            return (
              <tr
                key={key}
                className={`border-card-border border-b last:border-0 ${
                  mismatch ? 'bg-danger-soft/50' : ''
                }`}
              >
                <td className="py-1.5 pr-3 text-xs">{nutrientLabel(key)}</td>
                <td className="py-1.5 pr-3">
                  {goVal !== undefined ? (
                    <span className="readout">{goVal}</span>
                  ) : (
                    <span className="text-muted text-xs">缺值</span>
                  )}
                </td>
                <td className="py-1.5">
                  {pyItem === undefined ? (
                    <span className="text-muted text-xs">—</span>
                  ) : pyVal !== undefined ? (
                    <span className={`readout ${mismatch ? 'text-danger font-semibold' : ''}`}>
                      {pyVal}
                    </span>
                  ) : (
                    <span
                      className={`text-xs ${mismatch ? 'text-danger font-semibold' : 'text-muted'}`}
                    >
                      缺值
                    </span>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>

      {pyItem && (
        <div className="border-card-border text-muted border-t pt-2 text-xs">
          Python 讀到的別名：
          {pyItem.aliases.length > 0 ? pyItem.aliases.join('、') : '（無）'}
        </div>
      )}
    </Card>
  )
}
