// 冷啟動上傳的頁面：登入、清單、編輯與確認（後端為 src/test/coldstart.ts 的記憶體假實作）。
import { File as NodeFile } from 'node:buffer'

import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it } from 'vitest'

import type { Draft, SubmissionImage } from '@/api/client'
import {
  addProduct,
  addSubmission,
  coldstart,
  coldstartRequests,
  DECODED_BARCODE,
  LABEL_PREFILL,
  resetColdstart,
  TEST_PASSWORD,
} from '@/test/coldstart'
import { AUTOSAVE_MS } from '@/pages/SubmissionPage'
import { renderAt } from '@/test/render'

const WAIT = { timeout: 3000 }

beforeEach(() => {
  resetColdstart()
})

const writes = (suffix: string) =>
  coldstartRequests.filter((r) => r.method !== 'GET' && r.path.endsWith(suffix))

/**
 * 測試用的上傳檔：用 Node 的 File。jsdom 的 File 放進 FormData 後，請求本文會一直讀不完；
 * Node 的 File 則會被轉成字串，假後端只檢查有沒有 file 欄位。
 */
const pngFile = (name: string) =>
  new NodeFile(['x'], name, { type: 'image/png' }) as unknown as File

const labelImage: SubmissionImage = {
  kind: 'label',
  width: 800,
  height: 600,
  content_type: 'image/png',
  uploaded_at: '2026-10-16T01:00:00Z',
  preprocess: { quality_passed: true, warnings: [] },
}

/** 完整的草稿（每 100 毫升八項都有） */
const fullDraft = (patch: Draft = {}): Draft => ({
  barcode: DECODED_BARCODE,
  name: '無糖綠茶',
  content_unit: 'ml',
  net_content: 600,
  nutrition: {
    per_100: {
      energy_kcal: 0,
      protein_g: 0,
      fat_g: 0,
      saturated_fat_g: 0,
      trans_fat_g: 0,
      carbohydrate_g: 0.1,
      sugar_g: 0,
      sodium_mg: 8,
    },
  },
  ...patch,
})

/** 編輯頁的儲存狀態（頂部列的服務狀態也是 status，只在「人工確認」區塊內找）。 */
function saveStatus() {
  return within(screen.getByRole('region', { name: '人工確認' })).getByRole('status')
}

describe('登入', () => {
  it('未登入時顯示登入表單，登入後留在原頁面並顯示清單與登入者，可登出', async () => {
    const user = userEvent.setup()
    addSubmission({ draft: { name: '既有草稿' } })
    renderAt('/coldstart/submissions')
    expect(await screen.findByRole('heading', { name: '登入' }, WAIT)).toBeInTheDocument()

    await user.type(screen.getByRole('textbox', { name: '帳號' }), 'rick')
    await user.type(screen.getByLabelText('密碼'), 'wrong')
    await user.click(screen.getByRole('button', { name: '登入' }))
    expect(await screen.findByRole('alert', {}, WAIT)).toHaveTextContent('帳號或密碼錯誤')

    await user.clear(screen.getByLabelText('密碼'))
    await user.type(screen.getByLabelText('密碼'), TEST_PASSWORD)
    await user.click(screen.getByRole('button', { name: '登入' }))
    const table = await screen.findByRole('table', { name: '冷啟動上傳清單' }, WAIT)
    expect(within(table).getByText('既有草稿')).toBeInTheDocument()
    const banner = screen.getByRole('banner')
    expect(within(banner).getByText('測試員')).toBeInTheDocument()

    await user.click(within(banner).getByRole('button', { name: '登出' }))
    expect(await screen.findByRole('heading', { name: '登入' }, WAIT)).toBeInTheDocument()
    expect(within(banner).queryByText('測試員')).not.toBeInTheDocument()
  })

  it('開發工具頁不需要登入，也不顯示登入者', async () => {
    renderAt('/m2')
    expect(await screen.findByText('條碼、發票、營養標示尚無工具。', {}, WAIT)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '登出' })).not.toBeInTheDocument()
  })

  it('沒有設定資料庫時說明如何啟動', async () => {
    coldstart.dbDown = true
    renderAt('/coldstart/submissions')
    const alert = await screen.findByRole('alert', {}, WAIT)
    expect(alert).toHaveTextContent('資料庫或物件儲存未設定或無法連線')
    expect(alert).toHaveTextContent('make up')
  })
})

describe('上傳清單', () => {
  beforeEach(() => resetColdstart({ loggedIn: true }))

  it('依狀態篩選', async () => {
    const user = userEvent.setup()
    addSubmission({ draft: { name: '草稿甲' } })
    addSubmission({ status: 'rejected', draft: { name: '退回乙' }, reject_reason: '重複' })
    renderAt('/coldstart/submissions')
    const table = await screen.findByRole('table', { name: '冷啟動上傳清單' }, WAIT)
    expect(within(table).getByText('草稿甲')).toBeInTheDocument()
    expect(within(table).getByText('退回乙')).toBeInTheDocument()
    await user.click(screen.getByRole('radio', { name: '已退回' }))
    await waitFor(() => expect(within(table).queryByText('草稿甲')).not.toBeInTheDocument(), WAIT)
    expect(within(table).getByText('退回乙')).toBeInTheDocument()
  })

  it('以條碼查產品：顯示摘要或查無此產品', async () => {
    const user = userEvent.setup()
    addProduct()
    renderAt('/coldstart/submissions')
    const box = await screen.findByRole('textbox', { name: '查詢條碼' }, WAIT)
    await user.type(box, DECODED_BARCODE)
    await user.click(screen.getByRole('button', { name: '查詢' }))
    const summary = await screen.findByRole('region', { name: '產品摘要' }, WAIT)
    expect(summary).toHaveTextContent('既有的綠茶')
    expect(within(summary).getByRole('columnheader', { name: '每 100 毫升' })).toBeInTheDocument()

    await user.clear(box)
    await user.type(box, '12345678')
    await user.click(screen.getByRole('button', { name: '查詢' }))
    expect(await screen.findByText('查無此產品（12345678）。', {}, WAIT)).toBeInTheDocument()
  })

  it('新增上傳並上傳條碼照片後預填條碼；之後的輸入自動儲存並帶 If-Match', async () => {
    const user = userEvent.setup()
    renderAt('/coldstart/submissions')
    await user.click(await screen.findByRole('button', { name: '新增上傳' }, WAIT))
    // 跳到編輯頁，頂部仍標示在「上傳清單」
    const barcode = await screen.findByRole('textbox', { name: '條碼' }, WAIT)
    expect(barcode).toHaveValue('')
    expect(screen.getByRole('link', { name: /上傳清單/, current: 'page' })).toBeInTheDocument()

    await user.upload(screen.getByLabelText('上傳條碼照片'), pngFile('barcode.png'))
    await waitFor(() => expect(barcode).toHaveValue(DECODED_BARCODE), WAIT)
    const slot = screen.getByRole('region', { name: '條碼照片' })
    expect(slot).toHaveTextContent('品質通過')
    expect(slot).toHaveTextContent(`${DECODED_BARCODE}（EAN13）`)
    expect(saveStatus()).toHaveTextContent('已儲存')

    const version = [...coldstart.submissions.values()][0]!.updated_at
    await user.type(screen.getByRole('textbox', { name: '品名' }), '無糖綠茶')
    await user.type(screen.getByRole('textbox', { name: '每 100 公克或毫升・鈉' }), '8.0')
    expect(saveStatus()).toHaveTextContent('有未儲存的變更')
    await waitFor(() => expect(saveStatus()).toHaveTextContent('已儲存'), WAIT)

    const saves = writes('/draft')
    expect(saves).toHaveLength(1)
    expect(saves[0]!.ifMatch).toBe(version)
    // 空白欄位不送（不送 0），數字照輸入轉換
    expect(saves[0]!.body).toEqual({
      barcode: DECODED_BARCODE,
      name: '無糖綠茶',
      nutrition: { per_100: { sodium_mg: 8 } },
    })
    // 輸入框保留原字串
    expect(screen.getByRole('textbox', { name: '每 100 公克或毫升・鈉' })).toHaveValue('8.0')
  })

  it('不是數字的欄位標紅且不儲存', async () => {
    const user = userEvent.setup()
    const sub = addSubmission()
    renderAt(`/coldstart/submissions/${sub.id}`)
    const input = await screen.findByRole('textbox', { name: '每份・糖' }, WAIT)
    await user.type(input, '1,5')
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(saveStatus()).toHaveTextContent('不是合法的數字')
    await new Promise((r) => setTimeout(r, 1000))
    expect(writes('/draft')).toHaveLength(0)
  })
})

describe('營養標示讀取', () => {
  beforeEach(() => resetColdstart({ loggedIn: true }))

  it('營養標示照片下顯示讀取結果：預填格數、讀取警告、驗證未過與 OCR 文字行', async () => {
    const user = userEvent.setup()
    const image: SubmissionImage = {
      ...labelImage,
      preprocess: {
        quality_passed: true,
        warnings: [],
        label_reading: {
          columns: ['per_serving'],
          cells: [{ field: 'protein', basis: 'per_serving', value: '2.1', unit: 'g' }],
          lines: ['營養標示', '蛋白質 2.1 公克'],
          checks: [
            { rule: 'atwater', passed: false, detail: '標示 152，推算 120.0' },
            { rule: 'sugar_le_carb', passed: true, detail: '' },
          ],
          ocr_engine: 'paddleocr 3.0 mobile',
          warnings: ['LABEL_COLUMN_MISMATCH'],
        },
      },
    }
    const sub = addSubmission({ draft: { name: '餅乾' }, images: [image] })
    renderAt(`/coldstart/submissions/${sub.id}`)
    const slot = await screen.findByRole('region', { name: '營養標示照片' }, WAIT)
    expect(slot).toHaveTextContent('讀到 1 格，已預填空欄位')
    expect(slot).toHaveTextContent('部分營養素的欄數不符，未預填')
    expect(slot).toHaveTextContent('驗證未過：熱量與三大營養素推算')
    expect(slot).not.toHaveTextContent('糖 ≤ 碳水化合物')
    // 文字行收在可展開的區塊
    await user.click(within(slot).getByText('OCR 文字行（2）'))
    expect(within(slot).getByText('蛋白質 2.1 公克')).toBeVisible()
    expect(slot).toHaveTextContent('paddleocr 3.0 mobile')
  })
})

describe('營養標示預填', () => {
  beforeEach(() => resetColdstart({ loggedIn: true }))

  it('上傳營養標示照片後，預填值出現在表單，之後的自動儲存不會清掉', async () => {
    const user = userEvent.setup()
    const sub = addSubmission({ draft: { name: '餅乾' } })
    renderAt(`/coldstart/submissions/${sub.id}`)
    await screen.findByRole('textbox', { name: '品名' }, WAIT)

    await user.upload(screen.getByLabelText('上傳營養標示照片'), pngFile('label.png'))
    await waitFor(
      () =>
        expect(screen.getByRole('textbox', { name: '每份・蛋白質' })).toHaveValue(
          String(LABEL_PREFILL.protein_g),
        ),
      WAIT,
    )
    expect(screen.getByRole('textbox', { name: '每份・脂肪' })).toHaveValue(
      String(LABEL_PREFILL.fat_g),
    )
    expect(screen.getByRole('textbox', { name: '每份份量' })).toHaveValue(
      String(LABEL_PREFILL.serving_size),
    )
    expect(screen.getByRole('combobox', { name: '單位' })).toHaveValue(LABEL_PREFILL.content_unit)
    // 表單與伺服器一致：不是未儲存的變更，也不會自動送出一份沒有預填值的草稿
    expect(saveStatus()).toHaveTextContent('已儲存')
    await new Promise((r) => setTimeout(r, AUTOSAVE_MS + 300))
    expect(writes('/draft')).toHaveLength(0)
    expect(coldstart.submissions.get(sub.id)!.draft.nutrition?.per_serving).toEqual({
      protein_g: LABEL_PREFILL.protein_g,
      fat_g: LABEL_PREFILL.fat_g,
    })
  })

  it('上傳時本機尚未儲存的輸入保留，其餘欄位帶入預填值後一起儲存', async () => {
    const user = userEvent.setup()
    const sub = addSubmission({ draft: { name: '餅乾' } })
    renderAt(`/coldstart/submissions/${sub.id}`)
    await user.type(await screen.findByRole('textbox', { name: '每份・脂肪' }, WAIT), '8.5')
    await user.upload(screen.getByLabelText('上傳營養標示照片'), pngFile('label.png'))

    await waitFor(
      () =>
        expect(screen.getByRole('textbox', { name: '每份・蛋白質' })).toHaveValue(
          String(LABEL_PREFILL.protein_g),
        ),
      WAIT,
    )
    expect(screen.getByRole('textbox', { name: '每份・脂肪' })).toHaveValue('8.5')
    await waitFor(
      () =>
        expect(coldstart.submissions.get(sub.id)!.draft.nutrition?.per_serving).toEqual({
          protein_g: LABEL_PREFILL.protein_g,
          fat_g: 8.5,
        }),
      WAIT,
    )
    await waitFor(() => expect(saveStatus()).toHaveTextContent('已儲存'), WAIT)
  })
})

describe('預填來源（待核對）', () => {
  beforeEach(() => resetColdstart({ loggedIn: true }))

  it('預填欄位標示待核對，修改後取消；重傳較清楚的照片時換掉還沒改過的值', async () => {
    const user = userEvent.setup()
    const sub = addSubmission({ draft: { name: '餅乾' } })
    renderAt(`/coldstart/submissions/${sub.id}`)
    await screen.findByRole('textbox', { name: '品名' }, WAIT)

    await user.upload(screen.getByLabelText('上傳營養標示照片'), pngFile('label.png'))
    expect(await screen.findByText(/有 4 個欄位由照片預填/, {}, WAIT)).toBeInTheDocument()
    const protein = () => screen.getByRole('textbox', { name: '每份・蛋白質' })
    const fat = () => screen.getByRole('textbox', { name: '每份・脂肪' })
    expect(protein()).toHaveAccessibleDescription(/待核對/)
    expect(fat()).toHaveAccessibleDescription(/待核對/)
    // 人輸入的品名不標示
    expect(screen.getByRole('textbox', { name: '品名' })).not.toHaveAccessibleDescription(/待核對/)

    // 改脂肪：立刻取消標示，儲存後後端也不再列為預填
    await user.clear(fat())
    await user.type(fat(), '9.5')
    expect(fat()).not.toHaveAccessibleDescription(/待核對/)
    expect(screen.getByText(/有 3 個欄位由照片預填/)).toBeInTheDocument()
    await waitFor(
      () =>
        expect(coldstart.prefilled.get(sub.id)).not.toHaveProperty('nutrition.per_serving.fat_g'),
      WAIT,
    )
    await waitFor(() => expect(saveStatus()).toHaveTextContent('已儲存'), WAIT)

    // 重傳：新照片讀到蛋白質 2.4、沒讀到份量與脂肪
    coldstart.label = { protein_g: 2.4, content_unit: 'g' }
    await user.upload(screen.getByLabelText('上傳營養標示照片'), pngFile('label2.png'))
    await waitFor(() => expect(protein()).toHaveValue('2.4'), WAIT)
    expect(fat()).toHaveValue('9.5')
    expect(screen.getByRole('textbox', { name: '每份份量' })).toHaveValue('')
    expect(screen.getByText(/有 2 個欄位由照片預填/)).toBeInTheDocument()
    expect(coldstart.submissions.get(sub.id)!.draft).toEqual({
      name: '餅乾',
      content_unit: 'g',
      nutrition: { per_serving: { protein_g: 2.4, fat_g: 9.5 } },
    })
  })
})

describe('確認', () => {
  beforeEach(() => resetColdstart({ loggedIn: true }))

  it('條碼已存在（409）：顯示既有產品，選擇補照片到既有產品', async () => {
    const user = userEvent.setup()
    const existing = addProduct()
    const sub = addSubmission({ draft: fullDraft(), images: [labelImage] })
    renderAt(`/coldstart/submissions/${sub.id}`)
    await user.click(await screen.findByRole('button', { name: '確認並建立產品' }, WAIT))

    const alert = await screen.findByRole('alert', {}, WAIT)
    expect(alert).toHaveTextContent('此條碼的產品已存在')
    expect(within(alert).getByRole('region', { name: '既有產品' })).toHaveTextContent('既有的綠茶')
    await user.click(within(alert).getByRole('button', { name: '補照片到既有產品' }))

    expect(
      await screen.findByRole('region', { name: '已把照片補到既有產品' }, WAIT),
    ).toBeInTheDocument()
    const confirms = writes('/confirm')
    expect(confirms.map((r) => r.body)).toEqual([
      { mode: 'create', accept_warnings: false },
      { mode: 'add_images', product_id: existing.id, accept_warnings: false },
    ])
    // 確認後改為唯讀
    expect(screen.getByRole('textbox', { name: '品名' })).toHaveAttribute('readonly')
    expect(screen.queryByRole('button', { name: '確認並建立產品' })).not.toBeInTheDocument()
    expect(screen.getByText('已確認')).toBeInTheDocument()
  })

  it('欄位不完整（422）：列出並標紅缺少的欄位與照片', async () => {
    const user = userEvent.setup()
    const sub = addSubmission({ draft: { barcode: DECODED_BARCODE, content_unit: 'g' } })
    renderAt(`/coldstart/submissions/${sub.id}`)
    await user.click(await screen.findByRole('button', { name: '確認並建立產品' }, WAIT))

    const alert = await screen.findByRole('alert', {}, WAIT)
    expect(alert).toHaveTextContent('欄位尚未填完')
    expect(alert).toHaveTextContent('品名')
    expect(alert).toHaveTextContent('營養標示（每 100 公克）：鈉')
    expect(alert).toHaveTextContent('營養標示照片')
    const name = screen.getByRole('textbox', { name: '品名' })
    expect(name).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByRole('textbox', { name: '每 100 公克・鈉' })).toHaveAttribute(
      'aria-invalid',
      'true',
    )
    expect(screen.getByRole('textbox', { name: '每份・鈉' })).not.toHaveAttribute('aria-invalid')
    expect(screen.getByRole('region', { name: '營養標示照片' })).toHaveTextContent('缺少照片')
    // 填上後不再標紅
    await user.type(name, '餅乾')
    expect(name).not.toHaveAttribute('aria-invalid')
  })

  it('數值不一致（422）：勾選已核對後以 accept_warnings 再送一次成功', async () => {
    const user = userEvent.setup()
    const draft = fullDraft()
    draft.nutrition!.per_100!.sugar_g = 5
    const sub = addSubmission({ draft, images: [labelImage] })
    renderAt(`/coldstart/submissions/${sub.id}`)
    await user.click(await screen.findByRole('button', { name: '確認並建立產品' }, WAIT))

    const alert = await screen.findByRole('alert', {}, WAIT)
    expect(alert).toHaveTextContent('營養數值不一致')
    expect(alert).toHaveTextContent('糖大於碳水化合物')
    expect(alert).toHaveTextContent('每 100 毫升・糖')
    expect(alert).toHaveTextContent('預期 0.1，實際 5')
    const accept = within(alert).getByRole('button', { name: '照原樣存入' })
    expect(accept).toBeDisabled()
    await user.click(within(alert).getByRole('checkbox', { name: /我已核對標示確實如此/ }))
    await user.click(accept)

    expect(await screen.findByRole('region', { name: '已建立產品' }, WAIT)).toHaveTextContent(
      '無糖綠茶',
    )
    expect(writes('/confirm').map((r) => r.body)).toEqual([
      { mode: 'create', accept_warnings: false },
      { mode: 'create', accept_warnings: true },
    ])
  })

  it('數值不一致（422）後修改了數字：收起「照原樣存入」，重新確認時再檢查一次', async () => {
    const user = userEvent.setup()
    const draft = fullDraft()
    draft.nutrition!.per_100!.sugar_g = 5
    const sub = addSubmission({ draft, images: [labelImage] })
    renderAt(`/coldstart/submissions/${sub.id}`)
    await user.click(await screen.findByRole('button', { name: '確認並建立產品' }, WAIT))
    const alert = await screen.findByRole('alert', {}, WAIT)
    expect(within(alert).getByRole('button', { name: '照原樣存入' })).toBeInTheDocument()

    // 面板開著時改數字：人核對的是舊數字，不能照原樣放行新的
    const sugar = screen.getByRole('textbox', { name: '每 100 毫升・糖' })
    await user.clear(sugar)
    await user.type(sugar, '0')
    expect(screen.queryByRole('button', { name: '照原樣存入' })).not.toBeInTheDocument()
    expect(screen.getByText(/數值已修改，請重新按確認/)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '確認並建立產品' }))
    expect(await screen.findByRole('region', { name: '已建立產品' }, WAIT)).toBeInTheDocument()
    expect(writes('/confirm').map((r) => r.body)).toEqual([
      { mode: 'create', accept_warnings: false },
      { mode: 'create', accept_warnings: false },
    ])
    expect(writes('/draft').at(-1)!.body).toMatchObject({
      nutrition: { per_100: { sugar_g: 0 } },
    })
  })

  it('確認前先儲存未儲存的輸入，兩次寫入都帶最新版本', async () => {
    const user = userEvent.setup()
    const sub = addSubmission({ draft: fullDraft({ name: '' }), images: [labelImage] })
    renderAt(`/coldstart/submissions/${sub.id}`)
    await user.type(await screen.findByRole('textbox', { name: '品名' }, WAIT), '麥茶')
    await user.click(screen.getByRole('button', { name: '確認並建立產品' }))
    expect(await screen.findByRole('region', { name: '已建立產品' }, WAIT)).toHaveTextContent(
      '麥茶',
    )
    const [save] = writes('/draft')
    const [confirm] = writes('/confirm')
    expect(save!.body).toMatchObject({ name: '麥茶' })
    // 假後端會檢查 If-Match：確認成功表示帶的是儲存後的新版本
    expect(confirm!.ifMatch).not.toBe(save!.ifMatch)
  })

  it('已被其他人修改（412）：停止自動儲存，重新載入後顯示最新內容', async () => {
    const user = userEvent.setup()
    const sub = addSubmission({ draft: { name: '原本' } })
    renderAt(`/coldstart/submissions/${sub.id}`)
    const name = await screen.findByRole('textbox', { name: '品名' }, WAIT)
    // 別人在這之間改了
    coldstart.submissions.set(sub.id, {
      ...sub,
      draft: { name: '別人改的' },
      updated_at: '2026-10-16T09:00:00Z',
    })
    await user.type(name, '甲')

    const alert = await screen.findByRole('alert', {}, WAIT)
    expect(alert).toHaveTextContent('這筆上傳已被其他人修改，請重新載入')
    expect(saveStatus()).toHaveTextContent('已停止儲存')
    expect(screen.getByRole('button', { name: '確認並建立產品' })).toBeDisabled()
    await user.type(name, '乙') // 唯讀，輸入無效
    await new Promise((r) => setTimeout(r, 1000))
    expect(writes('/draft')).toHaveLength(1)

    await user.click(within(alert).getByRole('button', { name: '重新載入' }))
    await waitFor(
      () => expect(screen.getByRole('textbox', { name: '品名' })).toHaveValue('別人改的'),
      WAIT,
    )
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('退回：填原因後改為唯讀並顯示原因', async () => {
    const user = userEvent.setup()
    const sub = addSubmission({ draft: { name: '模糊照片' } })
    renderAt(`/coldstart/submissions/${sub.id}`)
    await user.type(await screen.findByRole('textbox', { name: '退回原因' }, WAIT), '照片不是包裝')
    await user.click(screen.getByRole('button', { name: '退回' }))
    expect(await screen.findByText('原因：照片不是包裝', {}, WAIT)).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: '品名' })).toHaveAttribute('readonly')
    expect(writes('/reject')[0]!.ifMatch).toBeTruthy()
  })
})
