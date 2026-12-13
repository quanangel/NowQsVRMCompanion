// Package config 汇集配置服务（记录 158 结构重构批 2）：
// 向前端暴露本地配置读写、头像模型目录访问与开机自启开关。
// 平台相关能力经 internal/platform 调用，业务数据由 settings 包持有。
package config
