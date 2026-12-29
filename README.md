# aetherupload-go

[中文](README.md) · [English](README.en.md)

**当前版本：v1.0.2**（以 [Releases](https://github.com/erikwang2013/aetherupload-go/releases) 为准）

> Go 语言编写的大文件分块上传库 —— [aetherupload-webman](https://github.com/erikwang2013/aetherupload-webman) 的 Go 移植。
> 纯标准库实现，零第三方依赖 · Go 1.24

## 项目简介

浏览器直接上传大文件绕不开三个难题：超过 `post_max_size` 就传不上去；网络一断就得从头再来；同样的文件被反复传输。AetherUpload 的做法是——在浏览器里把文件切片，逐块追加到服务端的一个临时文件，落盘时用文件内容的 md5 命名。于是**上传、断线续传、秒传、去重、完整性校验**共用同一套机制，全程不把整个文件读进内存，也不需要数据库。

`aetherupload-go` 完整移植了原 PHP 插件的服务端内核与前端脚本：

- **分块上传 / 断线续传**：按 `chunk_index` 顺序追加，重复分块幂等跳过，跳号只报错不销毁进度，支持弱网重试。
- **秒传（instant completion）**：开启后按 `resource_hash` 查 Redis，命中直接返回已有 `savedPath`，一个分块都不传。
- **完整性校验**：最后一块落盘前重算整份 md5 与客户端 hash 比对（`lax_mode` 可关闭）；按 MIME 类型复核扩展名白名单。
- **资源分组**：多组独立大小上限、扩展名白名单、目录、事件开关。
- **存储驱动**：默认本地磁盘；可选 S3 兼容对象存储（内置 SigV4 签名、PUT / multipart / HEAD / DELETE、302 预签名 URL）。
- **展示与下载**：`display` 内联展示、`download` 附件下载；`svg/html/js` 等可内联执行后缀强制下载；`X-Content-Type-Options: nosniff`；可交给 nginx `X-Accel-Redirect` 直发。
- **多语言**：内置中英文错误文案（`locale` 参数）。
- **事件**：`aetherupload.before_upload_complete` / `aetherupload.upload_complete`。
- **控制台能力**：`groups` 建目录、`build` 按磁盘重建秒传索引、`clean` 按 mtime 清理过期临时文件、`publish` 发布前端脚本。
- **HTTP 接入**：`Handler()` / `Mount(mux)` 提供标准 `net/http` 处理器，任意能接收 `http.Handler` 的路由器（chi、gin.WrapH、echo.WrapHandler…）均可挂载；也可直接调用 `Preprocess` / `SaveChunk` / `Display` / `Download`。

## 安装

```bash
go get github.com/erikwang2013/aetherupload-go
```

## 快速开始

```go
package main

import (
	"log"
	"net/http"
	"os"

	aetherupload "github.com/erikwang2013/aetherupload-go"
)

func main() {
	svc := aetherupload.New(aetherupload.Config{
		BasePath:          "/var/www/app", // 项目根目录（存储目录相对它）
		InstantCompletion: true,
		Redis:             aetherupload.NewRedisClient("127.0.0.1:6379", "", 0),
	})

	// 建 root_dir、_header 与各分组目录（等价 aetherupload:groups，必做）
	if code := svc.ListGroups(os.Stdout); code != 0 {
		os.Exit(code)
	}

	mux := http.NewServeMux()
	svc.Mount(mux) // 注册 4 条路由

	// 前端脚本：由内嵌资源提供（也可用 svc.Publish 落到 public/ 后由静态服务器托管）
	mux.Handle("/vendor/aetherupload/js/", aetherupload.AssetHandler())

	log.Fatal(http.ListenAndServe(":8080", mux))
}
```

不传 `BasePath` 时使用当前工作目录。所有配置零值都会回落到与原插件一致的默认值（见 `DefaultConfig()`）。

### 与其它框架配合

`svc.Handler()` 是标准 `http.Handler`：

```go
// chi
r.Handle("/aetherupload/*", svc.Handler())

// gin
r.Any("/aetherupload/*any", gin.WrapH(svc.Handler()))

// echo
e.Any("/aetherupload/*", echo.WrapHandler(svc.Handler()))
```

若路由器使用自己的路径参数语法，直接调用方法即可：

```go
svc.Preprocess   // POST
svc.SaveChunk    // POST
svc.Display(w, r, uri)
svc.Download(w, r, uri, newName)
```

路由级中间件通过 `Config.MiddlewarePreprocess / MiddlewareUploading / MiddlewareDisplay / MiddlewareDownload`（`[]aetherupload.Middleware`）配置，由 `Mount` 应用。

## 配置

`Config` 的 JSON 字段与原插件 `config/aetherupload.php` 一致，可直接从 JSON 加载（见 `config.example.json`）：

| 键 | 默认值 | 说明 |
|---|---|---|
| `instant_completion` | `false` | 开启秒传（需要 `Redis`） |
| `resource_redis_expire` | `604800` | 秒传记录 TTL（秒） |
| `root_dir` | `storage/app/aetherupload` | 上传根目录（相对 `base_path`） |
| `chunk_size` | `1000000` | 分块大小（字节），需小于服务器上传限值 |
| `resource_subdir_rule` | `month` | 子目录规则：`year` / `month` / `date` / `const` |
| `forbidden_extensions` | 22 个危险后缀 | 全局黑名单 |
| `extra_mime_types` | `{}` | 额外 MIME 映射，如 `{"psd":"image/vnd.adobe.photoshop"}` |
| `route_preprocess` / `route_uploading` / `route_display` / `route_download` | `/aetherupload/*` | 四条路由路径 |
| `lax_mode` | `false` | 宽松模式：跳过 md5 校验（同时放弃完整性与秒传） |
| `x_accel_redirect` | `false` | 交由 nginx `X-Accel-Redirect` 直发（仅 local 驱动生效） |
| `storage.driver` | `local` | `local` 或 `s3` |
| `storage.s3.*` | 见示例 | `endpoint/region/bucket/access_key/secret_key/path_style/prefix/multipart_threshold/payload_signing` |
| `groups.<name>` | `file` 组 | `group_dir`、`resource_maxsize`（0 不限）、`resource_extensions`、两个事件开关 |
| `base_path` | 当前目录 | 项目根目录 |

同一张表也可用于 Go 结构体字面量；`Redis`、`StorageOverride`、`EventHandler`、四个 `Middleware*` 字段通过代码注入，JSON 忽略。

## HTTP 接口

客户端脚本（`aetherupload-all.js`）与原插件保持同一协议。

### `POST {route_preprocess}`

表单字段：`resource_name`、`resource_size`、`group`、`resource_hash`（可空但必须出现）、`locale`。

```json
{
  "error": 0,
  "chunkSize": 1000000,
  "groupSubDir": "202612",
  "resourceTempBaseName": "9f3a1c2b4d5e6f70",
  "resourceExt": "gif",
  "savedPath": ""
}
```

秒传命中时 `savedPath` 非空，客户端不再上传分块。失败时 `error` 为本地化错误文案（HTTP 仍为 200）。

### `POST {route_uploading}`（multipart/form-data）

字段：`resource_chunk`（文件）、`resource_ext`、`chunk_total`、`chunk_index`（从 1 开始）、`resource_temp_basename`、`group`、`group_subdir`、`resource_hash`、`locale`。

```json
{"error": 0, "savedPath": ""}
```

最后一块成功后 `savedPath` 为 `<group>_<groupSubDir>_<md5>.<ext>`。

### `GET {route_display}/{uri}`

内联展示；`svg/svgz/html/htm/xml/xhtml/xht/xsl/js/mjs` 强制附件下载。S3 驱动返回 302 到预签名 URL；`x_accel_redirect=true` 时返回 `X-Accel-Redirect: /internal-aetherupload/<group_dir>/<subdir>/<name>`（nginx 的 `alias` 应指向 `root_dir`）。

```nginx
location /internal-aetherupload/ {
    internal;
    alias /var/www/app/storage/app/aetherupload/;
}
```

### `GET {route_download}/{uri}/{newName}`

附件下载，可重命名（`newName` 经消毒后拼接原始扩展名）。同样支持 S3 302 与 X-Accel。

## 前端脚本

`assets/js/` 内嵌原插件的 `aetherupload-all.js`、`aetherupload-core.js` 与项目宠物资源：

- 方式一：`http.Handle("/vendor/aetherupload/js/", aetherupload.AssetHandler())` 直接由 Go 进程提供，无需落盘。
- 方式二：`svc.Publish(os.Stdout)` 复制到 `{base_path}/public/vendor/aetherupload/js`（不覆盖已有文件）。

页面里引入 `<script src="/vendor/aetherupload/js/aetherupload-all.js"></script>`，按原插件写法调用 `aetherupload(this).setGroup('file').upload()` 即可。

## 秒传（Redis）

`Config.Redis` 实现 `aetherupload.Redis` 接口即可；库内置：

- `NewMemoryRedis()` —— 进程内实现，测试 / 单进程可用（写入时定期清理过期键）。
- `NewRedisClient(addr, password, db)` —— 纯标准库 RESP2 客户端，支持 `GET / SETEX / DEL / EXISTS / KEYS / HGET / HEXISTS / HDEL`；复用单条连接（断线自动重连一次，命令在客户端内串行），并实现 `RedisScanner`（`SCAN` 分批）供 `BuildRedisHashes` 使用。

记录布局与原插件一致：每条记录独立 key `aetherupload:resource:<group>_<hash>`（各自 TTL），读取时回退旧版单 hash `aetherupload_resource`；`BuildRedisHashes` 会清除两种布局后按磁盘现状重建。`Redis` 为 nil 时秒传静默跳过，其余功能不受影响。

## 对象存储（S3 兼容）

```go
aetherupload.Config{
	Storage: aetherupload.StorageConfig{
		Driver: "s3",
		S3: aetherupload.S3Config{
			Endpoint:       "http://127.0.0.1:9000", // 留空 = AWS 按 region 推导
			Region:         "us-east-1",
			Bucket:         "uploads",
			AccessKey:      "minioadmin",
			SecretKey:      "minioadmin",
			PathStyle:      aetherupload.BoolPtr(true), // 自托管通常 true
			Prefix:         "up/",
			PayloadSigning: "hash", // 华为云 OBS 等可设 "unsigned"
		},
	},
}
```

- 对象键：`{prefix}{group_dir}/{subdir}/{name}`，`root_dir` 不进入桶。
- 超过 `multipart_threshold`（默认 100MB）走 multipart，分片固定 64MB；失败自动 abort。
- 分块暂存与 `groups/build/clean` 仍作用于本地磁盘；`x_accel_redirect` 仅对 local 驱动生效。
- 读路径：`display` / `download` 302 到 5 分钟有效的预签名 URL，并保留 `Content-Disposition` 覆盖与内联黑名单语义。
- 内置 SigV4 签名以 AWS 官方测试向量锚定（见测试）。

## 事件

在分组里开启 `event_before_upload_complete` / `event_upload_complete`，并设置 `Config.EventHandler`：

```go
svc := aetherupload.New(aetherupload.Config{
	EventHandler: func(event string, payload any) {
		switch event {
		case aetherupload.EventBeforeUploadComplete:
			partial := payload.(*aetherupload.PartialResource)
			_ = partial
		case aetherupload.EventUploadComplete:
			resource := payload.(*aetherupload.Resource)
			_ = resource
		}
	},
})
```

## 控制台命令

```go
var buf bytes.Buffer
svc.ListGroups(&buf)            // 建目录并列出分组
svc.BuildRedisHashes(&buf)      // 按磁盘现状重建秒传索引
svc.CleanUpDirectory(&buf, 2)   // 清理 N 天前的 .part 与 _header 文件
svc.Publish(&buf)               // 发布前端脚本
```

或直接用随附 CLI：

```bash
go run ./cmd/aetherupload -config config.example.json -base /var/www/app -redis 127.0.0.1:6379 groups
go run ./cmd/aetherupload -config config.example.json -base /var/www/app -redis 127.0.0.1:6379 build
go run ./cmd/aetherupload -config config.example.json -base /var/www/app clean 2
go run ./cmd/aetherupload -config config.example.json -base /var/www/app publish
```

> `-config` 缺省时回落到内置默认配置；命令行参数需写在子命令之前。

## 安全边界

- 客户端可控的路径分量（`group_subdir` / `resource_temp_basename` / `resource_ext` / `resource_hash`）按白名单正则校验并限制 64 字节；`_` 不允许出现在分组名与子目录中（三段式 `savedPath` 以 `_` 分隔）。
- 请求体大小上限：`preprocess` 为 1 MiB，`uploading` 为 `chunk_size + 1 MiB`；超限直接拒绝，不会先完整解析/落临时文件。
- `savedPath` 解码校验三段均无路径穿越；`display` / `download` 的 `uri` 含 CRLF 等非法字符直接 404。
- 上传过程中增量校验大小（每块追加前检查 `已写入 + 本块`），避免超限文件写满磁盘。
- 最后一块复核 MIME 类型（`mime` 映射按原插件表，另支持 `extra_mime_types`），并要求检测类型与声明扩展名一致（同 MIME 别名如 jpg/jpeg 兼容）；白名单为空时仍硬拒可执行后缀（`php/phtml/jsp/asp/cgi/sh/...`）。
- 秒传索引在宽松模式（`lax_mode`）下也始终使用服务端计算出的 md5 建键，不信任客户端提交的 `resource_hash`。
- `download` 的重命名经控制字符与引号/斜杠消毒，杜绝响应头注入。
- 分块总数上限 10000；同一临时文件的分块处理按临时名加锁串行执行；无效/跳号分块只报错不清理进度，校验失败则清理 .part 与 header。
- `X-Content-Type-Options: nosniff` 全量返回。

### 部署建议

`preprocess` 每次请求都会创建一个空的 `.part` 与 `_header` 文件，库本身不内置配额。公网部署请通过 `MiddlewarePreprocess` 接入鉴权或限流中间件，并定时运行 `CleanUpDirectory`（如每日 cron）回收孤儿临时文件：

```go
svcCfg.MiddlewarePreprocess = []aetherupload.Middleware{rateLimit} // 你的限流/鉴权中间件
```

## 项目结构

```text
aetherupload-go/
├── doc.go / service.go            Service 门面与每请求分组快照
├── config.go                      Config 与默认值归一化
├── upload.go                      preprocess / uploading 业务逻辑
├── display.go                     display / download 与 X-Accel / 预签名
├── partial.go / header.go / resource.go   分块、断点 header、成品对象
├── saved_path.go / util.go        三段式路径编解码与工具
├── mime_types.go / detect_mime.go  MIME 映射与文件类型识别
├── storage.go / s3.go / s3_storage.go / sigv4.go  本地与 S3 存储驱动、SigV4 签名
├── redis.go / redis_saved_path.go / redis_resp.go   秒传索引、内存 Redis、RESP 客户端
├── console.go / assets.go         groups/build/clean/publish 与内嵌前端资源
├── http.go                        Handler / Mount 与中间件
├── cmd/aetherupload/              CLI 入口
├── VERSION / CHANGELOG.md         版本号与变更记录
├── assets/js/                     内嵌前端脚本与项目宠物
└── *_test.go                      单元测试（含 AWS 官方 SigV4 向量）
```

## 测试

```bash
go test ./...
go test -race ./...
```

## 许可

本项目代码遵循 [MIT License](LICENSE)。本项目移植自 `erikwang2013/aetherupload-webman`。

<!-- assets-license:start -->
## 视觉资产授权 / Visual Assets License

本项目的项目宠物（「以太兽」）、图片、图标与表情形态（包括 `assets/js/aetherupload-pet.svg` 与 `assets/js/pet-expressions/` 下的 SVG）**不是开源资产**，版权归作者所有。未经作者书面许可，不得复制、修改、再分发、公开传播或用于商业用途；商业使用需取得商业授权，联系 **erik@erik.xyz**。详见 [ASSETS-LICENSE.md](ASSETS-LICENSE.md)。

> 代码部分遵循仓库根目录 `LICENSE`；第三方素材（包括 `aetherupload-all.js` / `aetherupload-core.js` 内打包的第三方脚本）仍遵循其原许可证。
<!-- assets-license:end -->
