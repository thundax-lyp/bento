# BEN-08-01 独立接入复核

2026-12-15，BEN-P04 受阻。两个后端均未准入。以下仅记录 A 线独立开发环境。

## OpenShell

按[部署步骤](../../../deploy/local-providers/RUNBOOK.md)构建 DSH 0.2.2-rc.5 和派生镜像。Docker ARM64、PostgreSQL 17.12 独立 schema、签名测试 OIDC、完整 Chromium 160.0.8195.19。Gateway 和 CLI 0.1.6，专用本地状态、回环明文、开发用户免认证、独立 Ed25519 启动签名、Docker bridge supervisor。先确认 Gateway Connected 和数据库 ready，再执行 `node scripts/acceptance/run-ben-08-local.mjs openshell`。按登记归属删除测试沙盒，复核列表为空，停止专用 Gateway 和数据库。

- DSH 镜像 `sha256:6fd763edb3651119216d7d749575454d196d82de3361da585d99c0a0e2d6681e`，派生镜像 `sha256:644c3f3007a57b01df99cbef9fb9b05ac8bc22499dc0af61fbc507b06eed5cce`。
- 前置排错中 headless shell 登录连接关闭，临时转发诊断轮缺启动签名，分配超时。恢复仓库浏览器脚本、配置签名并换完整浏览器后，`d5e91b6` 通过（36.44 秒）。`a48daf1` 仅合入文档，另加本次 Go 测试日志（blob `2c9d3877386325cc85fb1f3ccc0fd8282e52c043`）复跑通过（28.65 秒）。
- 受控原件 `$RUN_ROOT/full.log`、`$RUN_ROOT/repeat.log` 包含代理决策、转发及浏览器结果。复跑日志 SHA-256 为 `7f5036ccdb6dae8d2b86cf46ec49ebdefe0f175961ec1b7f54715adf48b0f1e8`。

复跑预期与实测一致。两名测试成员经门户登录，分配后本人可访问 DSH，邻员访问应用 401，跨成员操作 404。仅切断本轮私有转发，绑定不可用时拒绝，恢复后重新授权。释放返回 202，丢弃首次确认后仍只有一笔成功释放，旧入口 401，重开兑换 303。Gateway 保留沙盒登记，数据库确认成员、分配键与卷不变，实例与绑定版本均更换。

| 复跑对象                   | 实测                                                                        |
| -------------------------- | --------------------------------------------------------------------------- |
| Workspace                  | f2509a62-035f-455d-b443-f4c41b2471aa                                        |
| 运行实例                   | c47a8a2f-6256-4ccc-9de5-70140b472ef7 → 21714c24-a736-4049-8d2b-218ad7c9dd01 |
| 卷                         | 8f83624b-a3c0-4167-b53a-b840aaebb9a8                                        |
| DSH 原会话标题读回         | session-24016f4f-41a3-4978-a712-6df88f3f0be3                                |
| PDF 写入摘要及重开字节一致 | 264d97cec48615ec4289b5e17b59ba493bada218b0e98be0d47195ee516a6f36            |

## E2B

已构建本机 ARM64 运行时归档，SHA-256 为 `0ce38a44e336ed48868e6f438fd856902f6d665ee48a2d67688f567c91bc18b5`。本机 M1 缺嵌套 KVM；共享 x86_64 服务器有 KVM 和 TUN，但未预留大页，默认 Embed 安装会修改宿主全局配置。未改共享主机。待环境负责人分配隔离 Embed 实例，按目标架构构建运行时和独立归档目录，配置 SDK 与专用数据库，执行 `node scripts/acceptance/run-ben-08-local.mjs embed`。核对停写、归档校验、销毁、新沙盒恢复及相同门户断言，按绑定清理。本轮未实测，[既有开发记录](BEN-08-PROVIDER-DEVELOPMENT.md)保留原范围。

## 生产缺口

两端分别待部署负责人和 MASTER 核准等效拓扑、负载和时限。逐端验证 P01 入口、副本、状态库、DNS、身份、管理和应用入口、计算与存储故障的恢复时间、恢复点、撤权与升级时限；P02 隔离压测、滚升和中断恢复；P03 退出取回、保留删除、配对恢复和销毁；P05 浏览器文件负载、权限审计、告警与维护。OpenShell 另缺生产私有转发、活跃连接撤权断连、Gateway 与状态库切换。单机断流和释放后 401 不能证明这些条件。
