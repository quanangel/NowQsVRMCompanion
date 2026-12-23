// Package appmeta 保存应用级版本元数据，供设置「关于」页与插件市场兼容性检查共用。
package appmeta

// Version 须与 build/config.yml 的 info.version 保持一致。
const Version = "0.107.0"

// PluginAPIVersion 是宿主当前支持的插件 API 主版本（manifest.apiVersion）。
const PluginAPIVersion = "1"
