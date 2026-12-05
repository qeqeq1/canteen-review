// Package assets 把前端构建产物打进二进制。
// embed 指令只能引用本包目录下的文件，因此本包必须位于项目根，
// 由 fs.Sub 取出 web/dist 作为站点根目录。
package assets

import "embed"

//go:embed all:web/dist
var FS embed.FS
