// 补全 wails3 生成的 build/windows/info.json 版本元数据。
// wails3 beta.34 的 info.json.tmpl 只给 fixed.file_version + 0409.ProductVersion，
// 缺 fixed.product_version（→ ProductVersionRaw=0.0.0.0）与 0409.FileVersion 字符串键
// （→ 资源管理器「文件版本」字符串缺失）。本脚本从已有值派生补齐，幂等。
// 挂在 common:update:build-assets 之后运行，确保每次重生成后元数据完整。
const fs = require('fs')
const path = require('path')

const p = path.join(__dirname, '..', 'build', 'windows', 'info.json')
const j = JSON.parse(fs.readFileSync(p, 'utf8'))
let changed = false

const fv = j.fixed && j.fixed.file_version
if (fv && !j.fixed.product_version) {
  j.fixed.product_version = fv
  changed = true
}

const tbl = j.info && j.info['0409']
if (tbl && !tbl.FileVersion) {
  tbl.FileVersion = tbl.ProductVersion || fv || ''
  changed = true
}

if (changed) {
  fs.writeFileSync(p, JSON.stringify(j, null, '\t') + '\n', 'utf8')
  console.log('complete-win-info: 补齐 fixed.product_version + 0409.FileVersion')
} else {
  console.log('complete-win-info: 已完整，无需改动')
}