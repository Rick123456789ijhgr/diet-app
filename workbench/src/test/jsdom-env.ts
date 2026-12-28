import { builtinEnvironments, type Environment } from 'vitest/environments'

/**
 * 繼承 Vitest 內建的 jsdom 環境，但保留 Node 原生的 AbortController／AbortSignal。
 *
 * Node 24 內建的 undici Request 會以嚴格 instanceof 檢查 signal，拒絕 jsdom 26 跨 realm 的
 * AbortSignal，導致 React Router v7 與 MSW 在 Node 24 下全面失敗；保留 Node 原生實作即可在
 * Node 22 與 Node 24 上同時穩定執行。
 */
const jsdomEnv: Environment = {
  ...builtinEnvironments.jsdom,
  async setup(global, options) {
    const NativeAbortController = global.AbortController
    const NativeAbortSignal = global.AbortSignal
    const NativeFormData = global.FormData
    const NativeFile = global.File
    const NativeBlob = global.Blob
    const teardown = await builtinEnvironments.jsdom.setup(global, options)
    global.AbortController = NativeAbortController
    global.AbortSignal = NativeAbortSignal
    global.FormData = NativeFormData
    global.File = NativeFile
    global.Blob = NativeBlob
    if (global.window) {
      global.window.AbortController = NativeAbortController
      global.window.AbortSignal = NativeAbortSignal
      global.window.FormData = NativeFormData
      global.window.File = NativeFile
      global.window.Blob = NativeBlob
    }
    return teardown
  },
}

export default jsdomEnv
