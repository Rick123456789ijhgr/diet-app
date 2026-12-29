import { describe, expect, it } from 'vitest'

import { aiLlmEnvFrom, aiStorageEnvFrom, lockfileState, storageEnvFrom } from './devEnv.mjs'

const from = (values) => (k) => values[k]

describe('啟動腳本的資料庫設定', () => {
  it('沒有 PGHOST、PGPORT 時用 localhost:5432', () => {
    const env = storageEnvFrom(from({ POSTGRES_USER: 'diet', POSTGRES_DB: 'diet' }))
    expect(env.DATABASE_URL).toBe('postgres://diet:@localhost:5432/diet?sslmode=disable')
  })

  it('主機與埠讀 PGHOST、PGPORT，帳號密碼經編碼', () => {
    const env = storageEnvFrom(
      from({
        POSTGRES_USER: 'a@b',
        POSTGRES_PASSWORD: 'p:w',
        POSTGRES_DB: 'diet',
        PGHOST: '127.0.0.1',
        PGPORT: '5433',
      }),
    )
    expect(env.DATABASE_URL).toBe('postgres://a%40b:p%3Aw@127.0.0.1:5433/diet?sslmode=disable')
  })

  it('已設定 DATABASE_URL 時原樣沿用', () => {
    const env = storageEnvFrom(from({ DATABASE_URL: 'postgres://x', PGPORT: '1' }))
    expect(env).toEqual({ DATABASE_URL: 'postgres://x' })
  })

  it('Python 唯讀連線只用 AI_DB_USER，絕不回退到 POSTGRES_USER', () => {
    expect(aiStorageEnvFrom(from({ POSTGRES_USER: 'diet', POSTGRES_DB: 'diet' }))).toEqual({})
    expect(
      aiStorageEnvFrom(
        from({
          AI_DB_USER: 'diet_ai_readonly',
          AI_DB_PASSWORD: 'p@w',
          POSTGRES_DB: 'diet',
          PGPORT: '5433',
        }),
      ),
    ).toEqual({
      DATABASE_URL: 'postgres://diet_ai_readonly:p%40w@localhost:5433/diet?sslmode=disable',
    })
    expect(aiStorageEnvFrom(from({ AI_DATABASE_URL: 'postgres://ro' }))).toEqual({
      DATABASE_URL: 'postgres://ro',
    })
  })

  it('只擷取非空的 LLM 設定給 Python，不洩漏其他環境變數', () => {
    expect(
      aiLlmEnvFrom(
        from({
          LLM_MODEL: ' gemini/gemini-2.5-flash ',
          LLM_API_KEY: 'sk-test',
          AI_LLM_TIMEOUT: '',
          POSTGRES_PASSWORD: 'secret',
        }),
      ),
    ).toEqual({
      LLM_MODEL: 'gemini/gemini-2.5-flash',
      LLM_API_KEY: 'sk-test',
    })
  })
})

describe('啟動腳本的前端套件檢查', () => {
  const fs = (files) => ({
    existsSync: (p) => p in files,
    statSync: (p) => ({ mtimeMs: files[p] }),
  })

  it('沒有 package-lock.json 時回報缺檔而不丟例外', () => {
    expect(lockfileState('lock', 'installed', fs({ installed: 1 }))).toBe('missing-lock')
  })

  it('依修改時間判斷是否需要重新安裝', () => {
    expect(lockfileState('lock', 'installed', fs({ lock: 1, installed: 2 }))).toBe('up-to-date')
    expect(lockfileState('lock', 'installed', fs({ lock: 2, installed: 1 }))).toBe('stale')
    expect(lockfileState('lock', 'installed', fs({ lock: 1 }))).toBe('stale')
  })
})
