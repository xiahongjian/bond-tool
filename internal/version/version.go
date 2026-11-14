// Package version 保存工具版本信息。
package version

// Version 是当前发布版本，默认值与源码同步。
//
// 必须是变量：发布构建时通过链接器覆盖，常量无法被 -ldflags 修改。
//
//	go build -ldflags "-X bond-tool/internal/version.Version=2.0.0" .
//
// 打包流程见 scripts/release.sh，二进制内版本不带 v 前缀。
var Version = "2.0.0"
