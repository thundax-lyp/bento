# BEN-03-03 Gateway 路由隔离和上游恢复

验收批次为 BEN-A04。A 线 checkout 为 `/Volumes/storage/workspace/bento-a`，起始提交为 `0fc1d4d3dd18ef9ce917a4622e351b054e3200c8`。本轮交付覆盖 Gateway 应用入口。双账号 PDF 查找和正文隔离沿用 [BEN-01-03 已有证据](BEN-01-03-SAVED-PDF-ISOLATION-VERIFICATION.md)。

## 环境与复跑

测试在 A 线独立运行，使用真实 Bento 门户与 Gateway HTTPS 监听、签名测试 OIDC、PostgreSQL 17.12 和两个独立的 HTTP 应用替身。每个替身使用自己的临时资源文件、应用 Cookie 和请求计数。故障注入关闭 Alice 上游 TCP 监听，随后在原地址重新监听并读取原文件。配置信息与持久绑定由测试 Provider 提供，模拟控制面仍能确认绑定、数据面暂不可达。Bento HTTPS 监听和两个上游均使用操作系统分配的回环端口。验收 PostgreSQL 实例使用独立临时目录和 Unix socket，结束后回收。

使用隔离 PostgreSQL 连接运行以下命令。测试自行建立并删除独立 schema。

```sh
BENTO_AUTH_TEST_DATABASE_URL='<isolated PostgreSQL DSN>' \
  go -C apps/bento-server test -race -count=1 -v -run '^TestGatewayRouteIsolationAndRecoveryHTTPS$' ./internal/server
npm run check
```

## 实测结果

2026-12-11 使用 Go 1.25.3 在 macOS arm64 上运行。原始日志及代码 SHA-256 保存在 A 线本地 `.git/evidence/ben-03-03-https.log`。

| 步骤                 | 结果                                                                                                                                                                                                                                           |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 建立双账号对照       | Alice、Bob 各自通过 OIDC 登录、打开 Workspace、兑换票据并读取独立资源。两个上游各收到一次兑换和一次读取。                                                                                                                                      |
| 检查拒绝边界         | 错环境 Cookie 返回 401，错环境票据返回 404。未知服务主机、无效路径和未经允许的 Bento 保留路由返回 404。两个上游请求计数均保持不变。                                                                                                            |
| 关闭 Alice 上游      | 使用有效环境 Cookie 的应用请求和新票兑换均返回带 `Cache-Control: no-store` 的 502。响应没有重定向或设置 Cookie。Bob 仍可读取自己的资源。                                                                                                       |
| 恢复原监听并重新取票 | 故障期间已消费的票据返回 404。门户为 Alice 的原 Workspace 签发新票，兑换后读取原资源文件。Workspace、操作 ID、分配键、卷标识、实例、版本及目标地址在故障前、故障中与恢复后相同。Provider 共收到两次分配调用，数据库共保留两条 Workspace 记录。 |

核准目标仍须在组织 OIDC 双账号、实际 HTTPS Ingress 和实际 Provider 所绑定的原生 DSH 上重跑，保留真实 Sandbox、Pod 和 PVC/PV 标识，以及前后绑定和上游流量证据。

## 历史验收记录

BEN-03-03 已在 A 线隔离 HTTPS、签名 OIDC、PostgreSQL 双账号环境中验证。错环境凭据、非法路由与未知服务主机均未抵达上游。合法访问在上游中断时返回 502，恢复后重新取票复用原 Workspace、资源和绑定，未触发额外分配。核准目标部署的 Ingress、Provider 和原生 DSH 待联验。
