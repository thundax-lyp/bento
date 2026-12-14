# BEN-01-03 已保存 PDF 的跨用户隔离

双成员隔离的正式依据来自核准 MVP。下方已保存 PDF 的隔离实验单独记录，不能替代真实成员入口的验证。相关 PR [#150](https://github.com/thundax-lyp/bento/pull/150)。

## 2026-12-14 正式验收判定

[核准 MVP 的 BEN-A01 实测](BEN-A01-DUAL-CLUSTER-BROWSER-VERIFICATION.md#2026-12-11-核准-mvp-目标)支持本场景通过。两名成员各自可用。跨账号入口和操作查询与不存在资源同为 404 且响应一致，已用票据返回 404，跨账号 WebSocket 被拒。下方已保存 PDF 的隔离验证另列，保留其原环境限定。

## 历史验证

场景归属 BEN-A01。起始提交为 `9cffe836777695eb0bccd352b487011bedd60ff3`。本次补跑已保存 PDF 的文件入口，与同场景的门户入口、操作查询、票据重放及实际 DSH WebSocket 结果一并核对。 [已有隔离双集群浏览器证据](BEN-A01-DUAL-CLUSTER-BROWSER-VERIFICATION.md)

## 隔离环境与复测

A 线 Linux Docker 主机上使用真实 Bento HTTPS 门户与 Gateway、PostgreSQL 17、签名测试 OIDC、Chrome 和两个原生 DSH `0.2.2-rc.5` 实例。每个账号通过门户正常登录和首次分配。Provider 使用测试绑定，每个 DSH 容器单独挂载临时 `/workspace`。Gateway 代理后方按实例记录文件请求计数。

在本次任务 checkout 中执行以下命令。入口构建当前仓库 DSH 镜像，启动各自的容器并执行 Go 竞态检测，结束后清理本次容器和镜像标签。

```sh
node scripts/acceptance/ben-01-03.mjs /path/to/playwright-core/index.mjs /path/to/chromium
npm run check
```

## 实测结果

2026-12-11 在 A 线运行 `TestSavedPDFIsolationBrowser`，Go 竞态检测通过。原始日志保存在 A 线 `evidence/ben0103-ZmEIDU-fixed-bind.log`，含三个验收入口文件的 SHA-256。

- Alice 和 Bob 分别完成签名 OIDC 回调和环境票据兑换，均通过原生界面保存各自 PDF，导入返回 201。
- 两个账号均可按文件名和完整保存路径查找自己的 PDF，HTTP 200 的路径和大小与导入回执一致。原生 `workspaceFiles/readBytes` 返回的路径、文件长度和 SHA-256 与源文件一致。
- 在 Bob 环境中请求按文件名、保存路径、带 SHA-256 的文件版本查找，以及使用 Bob 有效 DSH 会话标识读取文件正文。无环境凭据和携带 Alice 实际环境凭据各执行四项，共八项均由 Gateway 返回 401。响应体为空，响应头只有标准 HTTP 报文头，未泄露路径、正文或内网地址。
- Alice 在自己的环境查询 Bob 的文件名返回 404。两名账号随后均再次查找并读回自己的 PDF。两个上游的请求计数只包含本账号的查找和读回，证明跨账号请求没有抵达 Bob 实例。

现有 Gateway 授权边界满足隔离契约。本次开发状态为「已实现」，核准目标验收仍为「受阻」。

## 目标验收缺口

核准部署仍须提供组织 OIDC 双账号、真实 HTTPS Ingress 与环境通配域、实际 Workspace PVC 和平台到沙盒私网连通。用同一部署联合验收门户状态、跨用户文件入口、原生长连接与合法用户复验，并保留绑定和请求结果。

## 历史验收记录

BEN-01-03 已在隔离 HTTPS Gateway 与两个原生 DSH 实例完成已保存 PDF 的双账号回归。两人均可查找和读回自己的文件，跨账号元数据和正文请求被拒且无资源信息泄露，合法访问继续有效。已有隔离证据覆盖跨账号门户入口、操作查询和原生长连接。核准部署的组织账号、实际 Ingress、原生长连接与 PVC 上的 PDF 文件仍待同场复验。
