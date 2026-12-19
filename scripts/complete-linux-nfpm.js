// 补全 wails3 生成的 build/linux/nfpm/nfpm.yaml：recommends nodejs。
// 示例插件位于独立仓库 NowQsVRMCompanionPlugin，均为 Node.js sidecar（entry.command=node），
// 宿主本身不依赖 Node，故用 recommends（apt 默认随装）而非 depends。nfpm.yaml 会被 update:build-assets
// 从模板整体重生成，本脚本在重生成后幂等补齐，挂在 common:update:build-assets。
const fs = require('fs')
const path = require('path')

const p = path.join(__dirname, '..', 'build', 'linux', 'nfpm', 'nfpm.yaml')
const src = fs.readFileSync(p, 'utf8')
// 已有未注释的 recommends: 键 → 无需改动
if (/^recommends:/m.test(src)) {
  console.log('complete-linux-nfpm: 已完整，无需改动')
  process.exit(0)
}
const eol = src.includes('\r\n') ? '\r\n' : '\n'
const block = [
  '',
  '# 示例插件（独立仓库 NowQsVRMCompanionPlugin）为 Node.js sidecar；recommends 让 apt 默认随装（宿主本身非硬依赖）',
  'recommends:',
  '  - nodejs',
  '',
].join(eol)
fs.writeFileSync(p, src.replace(/\s*$/, '') + eol + block, 'utf8')
console.log('complete-linux-nfpm: 补齐 recommends: nodejs')