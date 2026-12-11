import { describe, expect, it } from 'vitest'

import {
  draftToForm,
  fieldEmpty,
  fieldLabel,
  fillPrefilled,
  formToDraft,
  formValueAt,
  inMissing,
  parseNumber,
  pendingFields,
  per100Label,
  sameDraft,
} from './coldstart'

describe('表單與草稿的轉換', () => {
  it('空白欄位省略（不送 0），文字去頭尾空白，數字照輸入轉換', () => {
    const form = draftToForm({})
    form.name = '  綠茶 '
    form.content_unit = 'ml'
    form.serving_size = '250'
    form.per_100.sodium_mg = '0'
    form.per_serving.sugar_g = '0.50'
    expect(formToDraft(form)).toEqual({
      draft: {
        name: '綠茶',
        content_unit: 'ml',
        serving_size: 250,
        nutrition: { per_serving: { sugar_g: 0.5 }, per_100: { sodium_mg: 0 } },
      },
      invalid: [],
    })
  })

  it('無法辨識的數字列為 invalid，不放進草稿', () => {
    const form = draftToForm({})
    form.net_content = '1,000'
    form.per_100.fat_g = '1e3'
    const { draft, invalid } = formToDraft(form)
    expect(invalid).toEqual(['net_content', 'nutrition.per_100.fat_g'])
    expect(draft).toEqual({})
  })

  it('草稿 → 表單 → 草稿保持不變', () => {
    const draft = {
      barcode: '4710088410108',
      name: '餅乾',
      net_content: 120,
      content_unit: 'g' as const,
      nutrition: { per_100: { energy_kcal: 512, sodium_mg: 300 } },
    }
    const form = draftToForm(draft)
    expect(form.net_content).toBe('120')
    expect(form.per_serving.energy_kcal).toBe('')
    expect(formToDraft(form).draft).toEqual(draft)
  })

  it('parseNumber：空白為 undefined，其餘格式為 NaN', () => {
    expect(parseNumber('  ')).toBeUndefined()
    expect(parseNumber('.5')).toBe(0.5)
    expect(parseNumber('12.')).toBe(12)
    expect(parseNumber('0x10')).toBeNaN()
    expect(parseNumber('１２')).toBeNaN()
  })

  it('parseNumber：與後端一致，不收負數與超過兩位小數（不替人捨入）', () => {
    expect(parseNumber('2.68')).toBe(2.68)
    expect(parseNumber('0')).toBe(0)
    expect(parseNumber('.25')).toBe(0.25)
    for (const t of ['1.005', '0.285', '-0.004', '-1', '+5', '.125']) {
      expect(parseNumber(t)).toBeNaN()
    }
  })

  it('sameDraft 忽略鍵的順序與空物件', () => {
    expect(sameDraft({ name: 'a', nutrition: {} }, { name: 'a' })).toBe(true)
    expect(
      sameDraft(
        { nutrition: { per_100: { fat_g: 1, sugar_g: 2 } }, name: 'a' },
        { name: 'a', nutrition: { per_100: { sugar_g: 2, fat_g: 1 }, per_serving: {} } },
      ),
    ).toBe(true)
    expect(sameDraft({ name: 'a' }, { name: 'b' })).toBe(false)
  })
})

describe('缺少欄位的對應', () => {
  it('missing 的上層路徑涵蓋其下各項', () => {
    expect(inMissing(['nutrition.per_100'], 'nutrition.per_100.sodium_mg')).toBe(true)
    expect(inMissing(['nutrition.per_100'], 'nutrition.per_serving.sodium_mg')).toBe(false)
    expect(inMissing(['name'], 'name')).toBe(true)
    expect(inMissing(['name'], 'name_en')).toBe(false)
  })

  it('fieldEmpty 依路徑檢查表單欄位', () => {
    const form = draftToForm({ name: '餅乾', nutrition: { per_100: { fat_g: 1 } } })
    expect(fieldEmpty(form, 'name')).toBe(false)
    expect(fieldEmpty(form, 'brand')).toBe(true)
    expect(fieldEmpty(form, 'nutrition.per_100.fat_g')).toBe(false)
    expect(fieldEmpty(form, 'nutrition.per_100.sodium_mg')).toBe(true)
    expect(fieldEmpty(form, 'nutrition.per_100')).toBe(true)
  })

  it('中文名稱：每 100 的單位依公克或毫升', () => {
    expect(fieldLabel('nutrition.per_100.sodium_mg', 'ml')).toBe('營養標示（每 100 毫升）：鈉')
    expect(fieldLabel('nutrition.per_serving.sugar_g')).toBe('營養標示（每份）：糖')
    expect(fieldLabel('images.label')).toBe('營養標示照片')
    expect(fieldLabel('net_content')).toBe('淨重或容量')
    expect(fieldLabel('unknown_field')).toBe('unknown_field')
    expect(per100Label('g')).toBe('每 100 公克')
    expect(per100Label('')).toBe('每 100 公克或毫升')
  })
})

describe('上傳後帶入後端預填的值', () => {
  const before = { name: '餅乾', nutrition: { per_serving: { protein_g: 1 } } }
  const after = {
    name: '餅乾',
    content_unit: 'g' as const,
    serving_size: 30,
    nutrition: { per_serving: { protein_g: 1, fat_g: 9.5 }, per_100: { sodium_mg: 150 } },
  }

  it('本機空白、後端這次填入的欄位帶入表單', () => {
    const form = draftToForm(before)
    const out = fillPrefilled(form, before, after)
    expect(out.content_unit).toBe('g')
    expect(out.serving_size).toBe('30')
    expect(out.per_serving.fat_g).toBe('9.5')
    expect(out.per_100.sodium_mg).toBe('150')
    expect(formToDraft(out).draft).toEqual(after)
    // 不改動傳入的表單
    expect(form.per_serving.fat_g).toBe('')
  })

  it('本機已輸入（尚未儲存）的值不覆蓋', () => {
    const form = { ...draftToForm(before), serving_size: '25' }
    form.per_serving = { ...form.per_serving, fat_g: '9.0' }
    const out = fillPrefilled(form, before, after)
    expect(out.serving_size).toBe('25')
    expect(out.per_serving.fat_g).toBe('9.0')
    expect(out.per_100.sodium_mg).toBe('150')
  })

  it('本機剛清空、後端這次沒改的欄位不會被填回去', () => {
    const form = { ...draftToForm(before), name: '' }
    form.per_serving = { ...form.per_serving, protein_g: '' }
    const out = fillPrefilled(form, before, after)
    expect(out.name).toBe('')
    expect(out.per_serving.protein_g).toBe('')
  })

  it('後端沒有預填（例如正面照片）時表單不變', () => {
    const form = { ...draftToForm(before), brand: '自己輸入' }
    expect(fillPrefilled(form, before, before)).toEqual(form)
  })
})

describe('重傳照片與待核對', () => {
  const first = {
    serving_size: 30,
    content_unit: 'g' as const,
    nutrition: { per_serving: { protein_g: 2.1, fat_g: 9.5 } },
  }
  // 重傳較清楚的照片：蛋白質換成新讀值，份量沒讀到被清空；脂肪是人改過的，後端不動
  const second = {
    content_unit: 'g' as const,
    nutrition: { per_serving: { protein_g: 2.4, fat_g: 9.5 } },
  }

  it('後端換掉或清空的預填值，本機仍是舊值時跟著更新', () => {
    const out = fillPrefilled(draftToForm(first), first, second)
    expect(out.per_serving.protein_g).toBe('2.4')
    expect(out.serving_size).toBe('')
    expect(formToDraft(out).draft).toEqual(second)
  })

  it('本機已改、尚未儲存的值不被重傳覆蓋', () => {
    const form = draftToForm(first)
    form.per_serving = { ...form.per_serving, protein_g: '2.2' }
    expect(fillPrefilled(form, first, second).per_serving.protein_g).toBe('2.2')
  })

  it('formValueAt 依路徑取值；不是單一欄位時為 undefined', () => {
    const form = draftToForm(first)
    expect(formValueAt(form, 'serving_size')).toBe('30')
    expect(formValueAt(form, 'nutrition.per_serving.protein_g')).toBe('2.1')
    expect(formValueAt(form, 'nutrition.per_serving')).toBeUndefined()
    expect(formValueAt(form, 'nutrition.per_serving.unknown')).toBeUndefined()
    expect(formValueAt(form, 'images.label')).toBeUndefined()
  })

  it('待核對：預填欄位中本機仍等於伺服器值的才標示', () => {
    const prefilled = ['content_unit', 'nutrition.per_serving.protein_g', 'serving_size']
    const form = draftToForm(first)
    expect(pendingFields(prefilled, form, first)).toEqual(prefilled)
    form.per_serving = { ...form.per_serving, protein_g: '2.2' }
    form.serving_size = ''
    expect(pendingFields(prefilled, form, first)).toEqual(['content_unit'])
  })
})
