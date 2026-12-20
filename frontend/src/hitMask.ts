// 主窗口交互掩码：每 HIT_CELL 个 CSS 像素一格，行优先位图（低位优先），
// 1 表示该格可接收鼠标；前端按渲染结果生成后经 WindowService.SetMainHitMask 上报宿主。
export const HIT_CELL = 4

export interface HitMaskData {
  cols: number
  rows: number
  bits: Uint8Array
}

export function gridSize(width: number, height: number): { cols: number; rows: number } {
  return {
    cols: Math.max(1, Math.ceil(width / HIT_CELL)),
    rows: Math.max(1, Math.ceil(height / HIT_CELL)),
  }
}

export function maskBytes(cols: number, rows: number): number {
  return Math.ceil((cols * rows) / 8)
}

export function setMaskBit(bits: Uint8Array, cols: number, x: number, y: number) {
  const idx = y * cols + x
  bits[idx >> 3] |= 1 << (idx & 7)
}

export function getMaskBit(bits: Uint8Array, cols: number, x: number, y: number): boolean {
  const idx = y * cols + x
  return ((bits[idx >> 3] >> (idx & 7)) & 1) !== 0
}

/** 将 src 中每个可交互格向四周膨胀 radius 格后并入 dest（给模型边缘留点击余量）。 */
export function dilateInto(
  dest: Uint8Array,
  cols: number,
  rows: number,
  src: Uint8Array,
  radius = 1,
) {
  for (let y = 0; y < rows; y++) {
    for (let x = 0; x < cols; x++) {
      if (!getMaskBit(src, cols, x, y)) continue
      const y0 = Math.max(0, y - radius)
      const y1 = Math.min(rows - 1, y + radius)
      const x0 = Math.max(0, x - radius)
      const x1 = Math.min(cols - 1, x + radius)
      for (let yy = y0; yy <= y1; yy++) {
        for (let xx = x0; xx <= x1; xx++) {
          setMaskBit(dest, cols, xx, yy)
        }
      }
    }
  }
}

export function bytesToBase64(bytes: Uint8Array): string {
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
