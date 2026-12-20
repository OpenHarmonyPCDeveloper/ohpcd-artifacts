// Package schemas 存放 distro 仓库 schema/ 目录下三份模式文件的副本，供格式核对使用。
//
// catalog.schema.json 与 manifest.schema.json 的副本与 distro 仓库 main 分支上的文件逐字节相同。
// discovery.schema.json 的副本只把 $id 里的门户主机名换成 portal.example（门户的地址不进本仓库），
// $id 不参与格式核对。各文件的来源提交号、git blob 编号与 SHA-256 记在 sources.json 里。
package schemas

import _ "embed"

// Catalog 是 catalog/*.json 清单文件的模式（catalog.schema.json）。
//
//go:embed catalog.schema.json
var Catalog []byte

// Discovery 是发现文档的模式（discovery.schema.json）。
//
//go:embed discovery.schema.json
var Discovery []byte

// Manifest 是 manifest.json 的模式（manifest.schema.json）。
//
//go:embed manifest.schema.json
var Manifest []byte
