# BEN-03-03 Gateway 路由隔离和上游恢复

两项拒绝取自核准的离线模拟。双集群实测覆盖后端不可达与恢复。103 响应头修复另有本地回归，未在集群重演。相关 PR [#164](https://github.com/thundax-lyp/bento/pull/164)。

## 2026-12-14 C 线 A04 最终判定

**BEN-03-03 验证通过。** 用户明确接受两项路由拒绝以离线模拟通过为准。后端中断和恢复使用真实双集群记录。本判定仅适用于 BEN-03-03。

### 两项拒绝的离线模拟

| 场景           | 生产代码与模拟边界                                                                              | 结果                                             | 正常对照                                          |
| -------------- | ----------------------------------------------------------------------------------------------- | ------------------------------------------------ | ------------------------------------------------- |
| 环境归属不匹配 | 实际 Gateway 处理应用请求。内存存储按环境主机查询虚构记录，标记值不参与匹配，记录器代替网络传输 | 401，`session_invalid`，绑定查询 0 次、转发 0 次 | 同环境 200，绑定查询和转发各 1 次                 |
| 非允许服务名   | 实际 hostRouter 与 EnvironmentHost 选择入口，计数器代替门户与环境处理器                         | 404，`unknown_host`，门户与代理均 0 次           | 合法单层环境主机命中代理 1 次，模拟处理器返回 204 |

两组均通过竞态检查。审计导出包含两次拒绝、一次允许、一次模拟转发，矛盾及解析错误均为零。主机正常对照直接进入计数器，不产生 Gateway 审计。模拟未使用真实跨环境凭据，未覆盖 PostgreSQL 实际凭据查询、真实网络拒绝流量或 DSH 独立接收日志。

```sh
go -C apps/bento-server test -race -count=1 -v -run '^(TestGatewayEnvironmentScope|TestServiceHostDispatch)$' ./internal/gateway ./internal/server > scope.log 2>&1
node scripts/acceptance/gateway-audit.mjs < scope.log > scope.json
```

### 启用审计的双集群恢复复验

实测基线为 C 线 `95bf549` 加本次审计代码，以运行二进制摘要标识部署版本。受控主机的 l4 临时双 K3s、CSI、真实 Provider、Keycloak、HTTPS、原生 DSH。两副本进程 SHA-256 均为 `e09834c4801223259df5d4cc9c26a5093fc8770aa8a68fd37c1447fd4fe8be29`。补测后复核构建清单中的非测试文件，摘要均一致。

北京时间 15:41:48 至 15:42:17 仅中断 Alice 后端路径。Alice 首页返回 502 和 no-store，Bob 读回原文件。恢复后 Alice 由门户重新进入原环境，首页 200，WebSocket 101 双向传帧。两人 PDF 摘要及四次绑定、Sandbox、Pod、PVC/PV 快照均保持一致。124 条入口记录全部匹配 Gateway，其中 17 条与浏览器事件匹配。三次签票不转发，Alice 的 77 次和 Bob 的 44 次逻辑转发目标均符合各自绑定，包含一次传输错误。临时资源已回收，常驻绑定及数据未变。

C 线本地 `.git/evidence/ben0303-audit-e09834c4/` 留存 scope.log、scope.json、joined.json 和原始记录。scope.log 的 SHA-256 为 `c98047a9512370a5c562e108fdc057568118f4012a9c54bc0b92bd39ffe909aa`。下文保留调整验收口径前的历史记录。

### PR #164 临时响应补测

上述部署记录对应 `7e36f7e` 的运行代码。后续仅对反向代理在 1xx 后清空响应头的行为补充关联头恢复。使用本地 HTTP 服务执行 `go -C apps/bento-server test -race -count=10 -run '^TestGatewayAuditEarlyHints$' ./internal/gateway`。修复前 103 后的 200 与 502 都缺失请求 ID。修复后两条路径均只返回一个与上游请求一致的 ID。此项在本地复验，未在双集群模拟 103。

## 2026-12-14 C 线 A04 早期复验

当时正式验收受阻。本次单独核准范围为授权成员的正常访问、后端不可达和原绑定恢复。路由拒绝仅复核已有记录。四线同步基线为 `50ba1bb2339f5026d38af0996db67ca21bad2bf6`。受控主机的 l4 使用独立的 `bento-l4-gw` 网络和临时卷，平台与沙盒 kube-system UID 分别为 `247472e6-0c1a-418c-80e9-21022ac3cdb5`、`d06c86af-1b3c-44d9-bbba-6c1d48459a34`。

### 运行版本和复跑

常驻与临时双副本均为 `765bf2a`，imageID 为 `sha256:e8e2f602cb177cb12be4c86e690a370a6d05764b729363b212c8e83ab7f04280`，各进程 SHA-256 为 `b692505243e6e12e921ff0f99e708880ff4548fee4ef3127c38c6e6fa609333d`。运行差异限 #159 PDF 扩展。原生 DSH 0.2.2-rc.5 重建后 imageID 为 `sha256:f5c3b14f724ef7d1ff1e579a69663b6f3e7bf62244ab497f9c29815da217b462`，Alice 容器内 host.mjs、client.mjs 摘要与基线源码一致。

1. 重新取得独占环境核准后，按本次配置新建两套 K3s v1.34.1、真实 Kubernetes Provider、Agent Sandbox 控制器、hostpath CSI、PostgreSQL 和独立 Keycloak。确认双副本可用、空库空卷。经本机 18084 转发到临时 Nginx HTTPS 30443，Chromium 校验本次证书公钥。两个独立浏览器上下文从门户登录并打开各自的 DSH，分别上传不同的 374 字节 PDF，均返回 201，读回并校验 SHA-256。
2. 核对 Alice 绑定后，仅在临时平台节点将其 DSH Pod 的单地址路由置为不可达，保留控制面、Pod 与卷。北京时间 14:53:27，Alice 在自己的环境重新打开首页，收到 502、`Cache-Control: no-store` 和 `Workspace application temporarily unavailable`。14:53:29 Bob 仍能通过 DSH 读回原文件。
3. 撤销该临时路由。14:53:49 从门户再次打开，入口兑换返回 303，原环境的 remote.mux 返回 101 并双向传帧。14:54:12、14:54:18 分别读回 Alice、Bob 的文件，摘要仍为 `1f2dfd13590dee63e5346a0b6f25b64ab6ef540504e12053bce0e8feac43b3e5`、`f8009a252cbb1bacbc60b9c49deb8f4b37519f9eee9d6a5f409c2d9e2a87e8c3`。

故障前、故障中两次及恢复后的快照去掉时间行后 SHA-256 均为 `d0b2e66008fe80ca90a7276f252330f5250036df5ff6c670d34ef545902f09d8`。仅两条记录，成员、Workspace、操作、分配键摘要、卷、实例、版本、目标和 Kubernetes UID 均未变。以下为 UID 前八位。

| 成员  | Workspace | 操作     | Sandbox  | Pod      | PVC      | PV       | 私有目标     |
| ----- | --------- | -------- | -------- | -------- | -------- | -------- | ------------ |
| Alice | d74b658e  | 542ca0d2 | d61cf983 | 99a9cded | 5dc1ffd8 | 53909709 | addr-01:3000 |
| Bob   | 7c5127bc  | e9fb8358 | 9c45bf88 | 5901467b | ffe40686 | 90ef18a7 | addr-02:3000 |

受控主机的 `$RUN_ROOT/ben0303-50ba1bb/evidence` 保存 normal.jsonl、入口日志摘录 http、before/during/under/after 和复跑脚本。该目录执行 `sha256sum -c ../SHA256SUMS` 校验通过，清单 SHA-256 为 `eb7e95c25130927a381df0f38c4896ca899ec77733881003d69e5a63dbe0f036`。临时集群、卷和转发已回收。常驻两个副本零重启，两块 PVC 仍绑定原 PV。

### 拒绝证据适用范围

- 错环境拒绝与无跨环境流量。下方历史记录中 401、404 与两个替身的请求计数不变相互印证。缺少当前 HTTPS 入口、真实 Provider 和两个原生 DSH 的对应流量记录。
- 非允许服务与端点。历史未知主机、无效路径及保留路由返回 404，两个替身均未收到请求。替身计数不能覆盖模板外的其他端点。仍需可关联版本、请求结果与实际转发目的地的合规记录。
- 本轮未执行跨环境凭据使用、会话重放、探测或越权测试。正常访问日志只能确认本轮访问路径。

### 同步 #161 后的只读复核

任务分支合入 `60b8ec9`。#161 调整了 Workspace 重开待确认的状态读取和门户展示，Gateway 和部署目录与复验基线一致。上述实测仍对应 `50ba1bb`，未在新 Server 二进制上复跑。

- 实现。Gateway 的 store.go 查询同时匹配凭据摘要、主机、票据类型和有效期。gateway.go 在代理前校验成员、Workspace、绑定摘要与登录状态，server.go 从绑定的 Target 提供后端地址。
- 配置。临时 Nginx 将门户及应用域请求交给 Bento Server。沙盒网络策略允许平台节点 `198.19.231.2/32` 访问 DSH TCP 3000。该配置无法证明某个请求是否实际转发。
- 记录。远端清单再次校验通过。临时入口摘录仅有三次 303 和一次 502。常驻入口可读日志另有六次 401、零次 404，来自其他时间和环境，无法确认拒绝原因或关联上游流量。两组记录均不足以补齐拒绝验收。

## A 线历史范围

验收批次为 BEN-A04。A 线 checkout 为 `$REPO_ROOT`，起始提交为 `0fc1d4d3dd18ef9ce917a4622e351b054e3200c8`。本轮交付覆盖 Gateway 应用入口。双账号 PDF 查找和正文隔离沿用 [BEN-01-03 已有证据](BEN-01-03-SAVED-PDF-ISOLATION-VERIFICATION.md)。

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
