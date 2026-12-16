// 旧版 WebKitGTK（< 2.40，例如 Debian 10 buster 的 WebKit2GTK 4.0 / 2.38.6）
// 缺少 webkit_uri_scheme_request_get_http_body：自定义 wails:// 协议处理器读不到
// fetch POST 的请求体，/wails/runtime 的 RPC 因此返回 422（Invalid runtime call:
// missing object value），主窗口拿不到配置、按钮点击无响应。
//
// scripts/build-linux-gtk3.sh 会修补 Wails 的 GTK3 assetserver：若请求头
// x-wails-body-b64 存在，就用 base64 解码结果作为请求体。这里在旧 WebKit
// 上安装一个兼容 transport，把同一份请求体额外以该请求头发送（真实 body 仍照常
// 发送，因此未打补丁的平台/现代 WebView 完全不受影响）。
//
// 检测方式：Wails Linux 自定义协议页面的 UA 末尾带 wails.io/...，其中
// "Version/16.0" 对应 WebKitGTK 2.38（Safari 16.0 世代）；WebKitGTK 2.40+
// 的 UA 为 Version/16.4 及以上且已提供 get_http_body，无需此兼容层。
import { setTransport, clientId } from '@wailsio/runtime'

const BODY_HEADER = 'x-wails-body-b64'
// 单块 32 KiB（base64 后约 43 KiB），低于 Wails 的 1024 块总上限，
// 可传输最大 32 MiB 的 RPC 参数。
const CHUNK_BYTES = 32 * 1024

function encodeBase64(bytes: Uint8Array): string {
  let binary = ''
  const step = 0x2000
  for (let i = 0; i < bytes.length; i += step) {
    const slice = bytes.subarray(i, i + step)
    let part = ''
    for (let j = 0; j < slice.length; j++) part += String.fromCharCode(slice[j])
    binary += part
  }
  return btoa(binary)
}

async function parseResponse(response: Response): Promise<unknown> {
  if (!response.ok) {
    const contentType = response.headers.get('Content-Type')
    if (contentType && contentType.includes('application/json')) {
      const json = await response.json()
      let err: Error
      switch (json.kind) {
        case 'ReferenceError':
          err = new ReferenceError(json.message)
          break
        case 'TypeError':
          err = new TypeError(json.message)
          break
        case 'RuntimeError':
          err = new Error(json.message)
          err.name = 'RuntimeError'
          break
        default:
          err = new Error(json.message)
      }
      ;(err as Error & { cause?: unknown }).cause = json.cause
      throw err
    }
    throw new Error(await response.text())
  }
  const contentType = response.headers.get('Content-Type')
  if (contentType && contentType.indexOf('application/json') !== -1) {
    return response.json()
  }
  return response.text()
}

function installLegacyBodyTransport(): void {
  const origin = window.location.origin
  const runtimeURL = origin + '/wails/runtime'

  async function post(headers: Record<string, string>, chunk: Uint8Array): Promise<Response> {
    const withBody: Record<string, string> = { ...headers, [BODY_HEADER]: encodeBase64(chunk) }
    const body = chunk.buffer.slice(chunk.byteOffset, chunk.byteOffset + chunk.byteLength) as ArrayBuffer
    return fetch(runtimeURL, { method: 'POST', headers: withBody, body })
  }

  setTransport({
    async call(objectID: number, method: number, windowName: string, args: unknown): Promise<unknown> {
      const payload: Record<string, unknown> = { object: objectID, method }
      if (args !== null && args !== undefined) payload.args = args
      const bodyBytes = new TextEncoder().encode(JSON.stringify(payload))
      const headers: Record<string, string> = {
        'x-wails-client-id': clientId,
        'Content-Type': 'application/json',
      }
      if (windowName) headers['x-wails-window-name'] = windowName

      let response: Response
      if (bodyBytes.length <= CHUNK_BYTES) {
        response = await post(headers, bodyBytes)
      } else {
        const total = Math.ceil(bodyBytes.length / CHUNK_BYTES)
        const chunkID = Math.random().toString(36).slice(2) + Date.now().toString(36)
        response = undefined as unknown as Response
        for (let i = 0; i < total; i++) {
          const chunk = bodyBytes.subarray(i * CHUNK_BYTES, (i + 1) * CHUNK_BYTES)
          const resp = await post(
            {
              ...headers,
              'x-wails-chunk-id': chunkID,
              'x-wails-chunk-index': String(i),
              'x-wails-chunk-total': String(total),
            },
            chunk,
          )
          if (!resp.ok) throw new Error(await resp.text())
          response = resp
        }
      }
      return parseResponse(response)
    },
  })
}

function needsLegacyBodyHeader(): boolean {
  const ua = typeof navigator === 'undefined' ? '' : navigator.userAgent
  if (!ua.includes('Linux') || !ua.includes('wails.io')) return false
  const match = /Version\/(\d+)(?:\.(\d+))?/.exec(ua)
  if (!match) return false
  const major = Number(match[1])
  const minor = Number(match[2] ?? '0')
  return major < 16 || (major === 16 && minor < 4)
}

if (needsLegacyBodyHeader()) {
  installLegacyBodyTransport()
}
