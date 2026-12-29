# Changelog

本项目记录所有值得注意的变更。格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循语义化版本。

## [Unreleased]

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
