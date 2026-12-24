// 模組三「產品資料庫」頁面測試：登入保護、搜尋篩選、缺值顯示、新增別名、Python 一致與差異提示。
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { HttpResponse } from 'msw'
import { beforeEach, describe, expect, it } from 'vitest'

import { catalogMock, resetCatalog } from '@/test/catalog'
import { coldstart, resetColdstart } from '@/test/coldstart'
import { renderAt } from '@/test/render'

const WAIT = { timeout: 3000 }

beforeEach(() => {
  resetColdstart()
  resetCatalog()
})

describe('產品資料庫頁面（模組三 Phase 5）', () => {
  it('未登入時顯示登入表單', async () => {
    renderAt('/m3/catalog')
    expect(await screen.findByRole('heading', { name: '登入' }, WAIT)).toBeInTheDocument()
  })

  it('可搜尋篩選品項、檢視缺值、新增手動別名與驗證重複錯誤，並顯示與 Python 一致', async () => {
    coldstart.loggedIn = true
    const user = userEvent.setup()
    renderAt('/m3/catalog')

    // 載入全部 2 筆
    const table = await screen.findByRole('table', { name: '食物清單' }, WAIT)
    expect(within(table).getByText('原味優酪乳')).toBeInTheDocument()
    expect(within(table).getByText('香蕉')).toBeInTheDocument()

    // 篩選只看食藥署食物
    await user.click(screen.getByRole('radio', { name: '食藥署食物' }))
    expect(await screen.findByText('共 1 筆', {}, WAIT)).toBeInTheDocument()
    expect(within(table).queryByText('原味優酪乳')).not.toBeInTheDocument()

    // 點選「香蕉」檢視詳情（含英文名、廢棄率、資料類別）與 Python 對照
    await user.click(within(table).getByText('香蕉'))
    expect(await screen.findByText('與 Python 一致', {}, WAIT)).toBeInTheDocument()
    expect(screen.getByText('Banana')).toBeInTheDocument()
    expect(screen.getByText('樣品基本資料')).toBeInTheDocument()
    expect(screen.getByText('38')).toBeInTheDocument()
    // 食藥署俗名不可刪除
    expect(screen.queryByRole('button', { name: '刪除別名 芎蕉' })).not.toBeInTheDocument()

    const compare = screen.getByRole('table', { name: '每 100 營養素與 Python 對照' })
    const transRow = within(compare).getByText('反式脂肪（公克）').closest('tr')!
    expect(within(transRow).getAllByText('缺值')).toHaveLength(2)

    // 新增別名成功，重複送出回 409 ALIAS_EXISTS；手動別名可刪除
    await user.type(screen.getByRole('textbox', { name: '新別名' }), '黃香蕉')
    await user.click(screen.getByRole('button', { name: '新增別名' }))
    expect(await screen.findByText('黃香蕉', {}, WAIT)).toBeInTheDocument()

    await user.type(screen.getByRole('textbox', { name: '新別名' }), '黃 香 蕉')
    await user.click(screen.getByRole('button', { name: '新增別名' }))
    expect(await screen.findByRole('alert', {}, WAIT)).toHaveTextContent('這個品項已經有相同的別名')

    await user.click(screen.getByRole('button', { name: '刪除別名 黃香蕉' }))
    expect(await screen.findByText('與 Python 一致', {}, WAIT)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '刪除別名 黃香蕉' })).not.toBeInTheDocument()
  })

  it('Python 讀取結果不一致時標出差異欄位；Python 無法連線時不阻擋 Go 端顯示', async () => {
    coldstart.loggedIn = true
    const user = userEvent.setup()
    catalogMock.pythonOverride = () =>
      HttpResponse.json({
        found: true,
        item: {
          ...catalogMock.items[1]!,
          per_100: { ...catalogMock.items[1]!.per_100, energy_kcal: '999' },
        },
      })

    renderAt('/m3/catalog')
    const table = await screen.findByRole('table', { name: '食物清單' }, WAIT)
    await user.click(within(table).getByText('香蕉'))

    expect(await screen.findByText('與 Python 有差異', {}, WAIT)).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('每 100 熱量')

    // 改為 Python 無法連唯讀 DB：Go 端資料仍在，只提示無法讀取 Python
    catalogMock.pythonOverride = () =>
      HttpResponse.json(
        { code: 'DB_UNAVAILABLE', message: 'Python 未設定 DATABASE_URL' },
        { status: 503 },
      )
    await user.click(screen.getByRole('button', { name: '重新對照' }))
    expect(await screen.findByText('無法讀取 Python', {}, WAIT)).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '香蕉' })).toBeInTheDocument()
  })
})
