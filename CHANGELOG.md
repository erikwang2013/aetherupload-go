# Changelog

本项目记录所有值得注意的变更。格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循语义化版本。

## [Unreleased]

## [v1.0.2] - 2026-12-29

### Changed

- 代码许可证改为 MIT（`LICENSE`）；中英文 README 补充代码许可与视觉资产授权说明。

## [v1.0.1] - 2026-12-29

### Security

- 宽松模式（`lax_mode`）完成上传时改用服务端计算的 md5 写入秒传索引，修复客户端可控 hash 造成的秒传投毒。
- `preprocess` / `uploading` 增加请求体大小上限（1 MiB / `chunk_size + 1 MiB`），避免无界 multipart 解析耗尽磁盘与内存。
- MIME 复核要求检测类型与声明扩展名一致（同 MIME 别名兼容），拒绝内容与后缀不符的上传。

### Fixed

- 同一临时文件的分块处理按临时名加锁，避免并发重复分块损坏 `.part` 与 header。
- 修复 `chunk_index` / `chunk_total` 溢出与 `phpInt` 回绕；`Service.Config()` 返回深拷贝。
- `Mount` 校验路由冲突/非法并返回错误，`Handler` 在配置非法时返回 500 而非 panic。
- `AssetHandler` 对目录请求返回 404，不再列出资源清单。
- `MemoryRedis` 写入时定期清理过期键。

### Performance

- `RedisClient` 复用单条 TCP 连接并在断线时重连一次；服务端错误回复不再触发重连。
- `BuildRedisHashes` 清空索引改用 `SCAN` + 分批 `DEL`（`RedisScanner`），避免 `KEYS` 阻塞 Redis。
- S3 HTTP 传输补齐空闲/握手/Expect 超时，控制面请求与响应体读取增加超时保护。

### Changed

- 移除未使用的 `PartialResource` 公开方法（`AppendFile` / `Delete` / `GetPath` / `GetRealPath` / `GetCompletePath`）；`S3Client` / `S3Storage` 收为内部类型；测试辅助方法移出生产代码。

### Tests

- 新增回归测试覆盖上述修复（99 个用例，语句覆盖率 86.2%）。

## [v1.0.0] - 2026-12-29

### Added

- 完整移植 aetherupload-webman 服务端内核：分块上传、断线续传、秒传（instant completion）、
  md5 完整性校验、资源分组、展示与下载、`X-Accel-Redirect`。
- 本地磁盘与 S3 兼容对象存储驱动（内置 SigV4 签名、PUT / multipart / HEAD / DELETE、
  302 预签名 URL；以 AWS 官方 SigV4 测试向量锚定）。
- 秒传 Redis 索引（独立 key + 独立 TTL、旧版单 hash 回退）、进程内 `MemoryRedis` 与
  纯标准库 RESP2 客户端。
- 控制台能力 `groups` / `build` / `clean` / `publish` 与 `cmd/aetherupload` CLI。
- 标准库 `http.Handler`（`Handler()` / `Mount`）、路由中间件、分组事件回调、
  中英文错误文案。
- 内嵌前端脚本（`aetherupload-all.js` / `aetherupload-core.js` / 项目宠物资源）。
- 中英文独立 README（`README.md` / `README.en.md`，互相链接切换）。
- 单元测试覆盖上传/续传/秒传/校验/展示下载/S3/SigV4/Redis/控制台等核心路径。
