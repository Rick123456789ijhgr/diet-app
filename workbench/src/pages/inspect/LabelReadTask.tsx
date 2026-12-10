// 單張檢視的「標示讀取」任務（模組二 Phase 5）：前處理 → OCR → 欄位解析 → 欄基準判斷 → 邏輯驗證。
import { Crop, ListOrdered, ScanText, TextQuote } from 'lucide-react'
import { useMemo, useState } from 'react'

import {
  api,
  artifactUrl,
  unwrap,
  type ConfigOverride,
  type LabelQuantity,
  type LabelReadResult,
  type OverrideValue,
  type Point,
} from '@/api/client'
import { ConfigIO } from '@/components/ConfigIO'
import { ImageViewer } from '@/components/ImageViewer'
import { EmptyState, MainView, ReadoutBlock, Split } from '@/components/layout/Workspace'
import { FOUND, Quad, Rect, TRUTH } from '@/components/overlays'
import { ParamForm } from '@/components/ParamForm'
import {
  AnalysisFrame,
  DataTable,
  Legend,
  Metric,
  MetricGrid,
  StatusCard,
  WarningBadges,
} from '@/components/results'
import { StepsTable } from '@/components/StepsTable'
import { Badge, InfoTip, Segmented } from '@/components/ui/primitives'
import { withIcon } from '@/components/ui/withIcon'
import { useAnalysis } from '@/hooks/useAnalysis'
import { useConfigClass } from '@/hooks/useConfigSchemas'
import { labelColumnText, labelFieldText, ruleText } from '@/lib/text'

import { InspectWorkspace, type InspectShared } from './shared'

type ViewKind = 'located' | 'ocr' | 'lines' | 'steps'

const VIEWS = [
  { value: 'located' as const, label: withIcon(Crop, '定位') },
  { value: 'ocr' as const, label: withIcon(ScanText, 'OCR 文字框') },
  { value: 'lines' as const, label: withIcon(TextQuote, '文字行') },
  { value: 'steps' as const, label: withIcon(ListOrdered, '步驟') },
]

/** 讀取請求的設定：讀取參數＋巢狀的前處理參數（LabelReadConfig.preprocess 為 LabelConfig）。 */
type ReadBody = Record<string, OverrideValue | ConfigOverride>

/** 數值與單位，照後端的十進位字串原樣顯示（前端不換算）。 */
const quantityText = (q: LabelQuantity | undefined) => (q ? `${q.value} ${q.unit}`.trim() : '—')

/** 欄位依標示上由上到下的順序（表頭欄位在前）。 */
const FIELD_ORDER = [
  'serving_size',
  'servings',
  'energy',
  'protein',
  'fat',
  'saturated_fat',
  'trans_fat',
  'carbohydrate',
  'sugar',
  'sodium',
]
const byFieldOrder = (a: string, b: string) => {
  const i = (f: string) => (FIELD_ORDER.includes(f) ? FIELD_ORDER.indexOf(f) : FIELD_ORDER.length)
  return i(a) - i(b)
}

/**
 * 標示讀取任務（`LabelReadConfig`）。
 *
 * - 讀取參數（文字排版、邏輯驗證容許誤差）在此任務設定；前處理參數與「營養標示」任務共用同一組
 *   （`preprocess`），在那邊調好的定位與校正參數會直接帶過來。
 * - 後端與冷啟動上傳的 `ParseLabel` 是同一個流程；合成營養標示帶有欄位真值時，後端以 E2 的判定
 *   逐格比對（`evaluation.label.compare_fields`），前端只負責顯示，不自行比對或計算數值。
 */
export function LabelReadTask({
  shared,
  config,
  setConfig,
  preprocess,
  setPreprocess,
}: {
  shared: InspectShared
  /** 讀取參數的覆寫（不含 preprocess） */
  config: ConfigOverride
  setConfig: (c: ConfigOverride) => void
  /** 前處理參數的覆寫；與「營養標示」任務共用 */
  preprocess: ConfigOverride
  setPreprocess: (c: ConfigOverride) => void
}) {
  const read = useConfigClass('LabelReadConfig')
  const label = useConfigClass('LabelConfig')
  const { pipeline } = shared
  const [view, setView] = useState<ViewKind>('located')
  const image = pipeline.image

  // useAnalysis 以物件參考判斷防抖是否跟上，組合後的設定必須是穩定的參考
  const body = useMemo<ReadBody>(
    () => (Object.keys(preprocess).length > 0 ? { ...config, preprocess } : config),
    [config, preprocess],
  )
  const analysis = useAnalysis<LabelReadResult, ReadBody>({
    name: 'label_read',
    imageId: image?.image_id,
    config: body,
    run: (imageId, cfg, signal) =>
      unwrap(
        api.POST('/workbench/v1/dev/label-read', {
          body: { image_id: imageId, config: Object.keys(cfg).length > 0 ? cfg : undefined },
          signal,
        }),
      ),
  })
  const configError = analysis.configError

  return (
    <InspectWorkspace
      shared={shared}
      changed={Object.keys(config).length + Object.keys(preprocess).length}
      busy={pipeline.pending || analysis.busy}
      params={
        read.schema && label.schema ? (
          <div className="space-y-5">
            <ParamForm
              schema={read.schema}
              overrides={config}
              onChange={setConfig}
              invalidField={configError?.field}
              invalidMessage={configError?.message}
            />
            <div className="border-card-border border-t pt-4">
              <h3 className="mb-3 flex items-center gap-1 text-sm font-semibold">
                前處理
                <InfoTip text="與「營養標示」任務共用同一組參數；全部步驟關閉等於直接對原圖做 OCR（E2 的「原圖」方法）。" />
              </h3>
              <ParamForm
                schema={label.schema}
                overrides={preprocess}
                onChange={setPreprocess}
                invalidField={configError?.field}
                invalidMessage={configError?.message}
              />
            </div>
          </div>
        ) : (
          <EmptyState>載入參數結構中…</EmptyState>
        )
      }
      // 匯入／匯出只處理讀取參數；前處理參數在「營養標示」任務匯入／匯出
      io={read.schema && <ConfigIO schema={read.schema} overrides={config} onImport={setConfig} />}
    >
      <AnalysisFrame
        pipeline={pipeline}
        analysis={analysis}
        ready={!!read.schema && !!label.schema}
      >
        {({ data: r, roundTripMs }, img) => {
          const truthQuad = img.truth?.quad as Point[] | undefined
          const failed = r.checks.filter((c) => !c.passed)
          const tone =
            r.cells.length === 0 ? 'bad' : r.warnings.length || failed.length ? 'warn' : 'ok'
          // 欄位表：列為欄位、欄為判斷出的欄基準；判斷不出時改列出各欄位依位置讀到的所有值
          const cellOf = new Map(r.cells.map((c) => [`${c.field}|${c.basis}`, c]))
          const fields = [
            ...new Set([...r.cells.map((c) => c.field), ...r.fields.map((f) => f.field)]),
          ].sort(byFieldOrder)
          // 真值沒有任何欄位（total 為 0）時不算比例、也不判定通過，顯示「—」
          const scored = r.truth && r.truth.total > 0 ? r.truth : null
          const readout = (
            <>
              <StatusCard
                tone={tone}
                title={r.cells.length === 0 ? '沒有讀到確定的格' : `讀到 ${r.cells.length} 格`}
                badges={
                  <>
                    {r.warnings.length > 0 && <WarningBadges codes={r.warnings} tone="accent" />}
                    {failed.map((c) => (
                      <Badge key={c.rule} tone="warn" title={c.detail || undefined}>
                        驗證未過：{ruleText(c.rule)}
                      </Badge>
                    ))}
                  </>
                }
                detail={[img.description, r.ocr_engine, `往返 ${roundTripMs.toFixed(0)} ms`]}
              />
              <ReadoutBlock title="指標">
                <MetricGrid>
                  <Metric
                    wide
                    label="欄基準"
                    value={
                      r.columns.length ? r.columns.map(labelColumnText).join('、') : '判斷不出'
                    }
                    help="依表頭判斷各數值欄是每份或每 100 公克／毫升；判斷不出時營養素不指定欄，交給人選。"
                  />
                  <Metric
                    label="欄位正確"
                    value={scored ? `${scored.correct} / ${scored.total}` : '—'}
                    delta={
                      scored ? `${((scored.correct / scored.total) * 100).toFixed(0)}%` : undefined
                    }
                    good={scored ? scored.correct === scored.total : undefined}
                    help="與合成影像欄位真值逐格比對（判定與 E2 相同：數值與單位都要對）；上傳照片沒有真值。"
                  />
                  <Metric
                    label="文字框"
                    value={`${r.boxes.length}`}
                    help="OCR 找到的文字框數；文字行由這些框依垂直重疊排成。"
                  />
                </MetricGrid>
                {r.truth_error && (
                  <p className="text-danger mt-2 text-xs">真值格式錯誤：{r.truth_error}</p>
                )}
              </ReadoutBlock>
              <ReadoutBlock title="讀到的欄位">
                {fields.length === 0 ? (
                  <EmptyState>沒有讀到任何欄位</EmptyState>
                ) : r.columns.length > 0 ? (
                  <DataTable
                    label="讀到的欄位"
                    columns={['欄位', ...r.columns.map(labelColumnText)]}
                    rows={fields.map((f) => {
                      const header = cellOf.get(`${f}|`)
                      return [
                        labelFieldText(f),
                        ...r.columns.map((col, i) =>
                          // 表頭欄位（每一份量、份數）沒有欄基準，只放在第一欄
                          header
                            ? i === 0
                              ? quantityText(header)
                              : ''
                            : quantityText(cellOf.get(`${f}|${col}`)),
                        ),
                      ]
                    })}
                  />
                ) : (
                  <DataTable
                    label="讀到的欄位"
                    columns={['欄位', '依位置讀到的值']}
                    rows={r.fields
                      .slice()
                      .sort((a, b) => byFieldOrder(a.field, b.field))
                      .map((f) => [
                        labelFieldText(f.field),
                        f.values.map((v) => quantityText(v)).join('、'),
                      ])}
                  />
                )}
              </ReadoutBlock>
              {r.truth && (
                <ReadoutBlock title="真值比對">
                  <DataTable
                    label="真值比對"
                    columns={['欄位', '欄', '真值', '讀到', '判定']}
                    rows={r.truth.cells.map((c) => [
                      labelFieldText(c.field),
                      c.column ? labelColumnText(c.column) : '—',
                      quantityText(c.expected),
                      quantityText(c.got),
                      <Badge key="v" tone={c.correct ? 'primary' : 'danger'}>
                        {c.correct ? '正確' : c.got ? '錯誤' : '沒讀到'}
                      </Badge>,
                    ])}
                  />
                </ReadoutBlock>
              )}
              {r.checks.length > 0 && (
                <ReadoutBlock title="邏輯驗證">
                  <DataTable
                    label="邏輯驗證"
                    columns={['規則', '結果', '說明']}
                    rows={r.checks.map((c) => [
                      ruleText(c.rule),
                      <Badge key="v" tone={c.passed ? 'primary' : 'warn'}>
                        {c.passed ? '通過' : '未過'}
                      </Badge>,
                      c.detail,
                    ])}
                  />
                </ReadoutBlock>
              )}
            </>
          )
          const isImage = view === 'located' || view === 'ocr'
          return (
            <Split
              readout={readout}
              main={
                <MainView
                  scroll={!isImage}
                  toolbar={
                    <Segmented label="檢視" value={view} onChange={setView} options={VIEWS} />
                  }
                  footer={
                    view === 'located' ? (
                      <Legend
                        items={[
                          { color: FOUND, label: '找到的四角' },
                          { color: TRUTH, label: '真實四角（合成影像，虛線）' },
                        ]}
                      />
                    ) : view === 'ocr' ? (
                      `前處理後交給 OCR 的影像（${r.image.width}×${r.image.height} px）與找到的文字框。`
                    ) : undefined
                  }
                >
                  {view === 'located' ? (
                    <ImageViewer
                      fill
                      src={artifactUrl(img.image_id)}
                      width={img.width}
                      height={img.height}
                      alt="找到的表格四角"
                      overlay={(px) => (
                        <>
                          {truthQuad && <Quad points={truthQuad} color={TRUTH} px={px} dashed />}
                          <Quad points={r.quad} color={FOUND} px={px} />
                        </>
                      )}
                    />
                  ) : view === 'ocr' ? (
                    <ImageViewer
                      fill
                      src={artifactUrl(r.image.artifact_id)}
                      width={r.image.width}
                      height={r.image.height}
                      alt="OCR 文字框"
                      overlay={(px) => (
                        <>
                          {r.boxes.map((b, i) => (
                            <Rect key={i} box={b} color={FOUND} px={px} />
                          ))}
                        </>
                      )}
                    />
                  ) : view === 'lines' ? (
                    r.lines.length === 0 ? (
                      <EmptyState>OCR 沒有找到文字</EmptyState>
                    ) : (
                      <ol className="tabular space-y-1 p-4 text-sm" aria-label="OCR 文字行">
                        {r.lines.map((line, i) => (
                          <li key={i}>{line}</li>
                        ))}
                      </ol>
                    )
                  ) : (
                    <StepsTable steps={r.steps} />
                  )}
                </MainView>
              }
            />
          )
        }}
      </AnalysisFrame>
    </InspectWorkspace>
  )
}
