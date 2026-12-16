# BEN-13-04 授权处置审计开发验证

任务在 `/Volumes/storage/workspace/bento-b` 的 `codex/ben-13-04-disposition-audit` 分支执行，起点 `2637f85ee563ade4ff458042f59411434a7d0867`。开发验证使用回环地址上的独占 PostgreSQL 17.11 与 17.12 容器、测试隔离 schema、HTTPS 测试门户、模拟 OIDC 和 Chromium。

| 入口                     | 核对行为                                                                                                                                                                                                                                                                   |
| ------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 成员退出与强制撤权       | 运营处置页按原 Workspace 查到退出操作、操作者、原因和生效时间。原操作查询返回撤权、断连请求、旧写入权和保留状态。已撤销的会话查询返回 `401`，其他成员查原操作返回 `404`。                                                                                                  |
| 组织工单、授权取回与领取 | 运营按完整工单编号查询，匹配项只返回 Workspace 和取回操作 ID。处置页关联原退出、取回授权人、原因和领取审计。领取审计区分授权时间、结果和外部交接，服务端完成传输后外部交接仍为 `unconfirmed`。普通成员访问工单和领取审计返回 `403`，把领取 ID 用于另一取回操作返回 `404`。 |
| 销毁申请与处置           | 运营从销毁操作追到原 Workspace、申请、确认人、授权时刻、数据范围、备份规则、执行人和执行原因。有效的申请人会话可查询自身申请关联的操作 ID 和处置结论。同 Workspace 的另一申请不会继承结果，其他成员查申请返回 `404`。在线删除、CSI 回收、容量恢复和备份状态分列。          |
| 长期待确认结案           | 运营从结案记录的 Workspace 和操作 ID 回读原处置、结案证据类型、残留项和后续动作。成员门户仅展示本人结案或保护状态，按他人 Workspace 筛选结果为空。普通成员访问运营结案列表返回 `403`。                                                                                     |

工单查询使用 `POST /api/v1/ops/disposition-tickets`，工单编号通过请求体提交。运营摘要复用既有 Workspace 绑定核对和原操作查询，领取审计链接指向已有 GET。新增响应未投影领取核验引用、领取文件路径、确认 ID、请求幂等键及原始后端回执。普通成员的处置结论按字段名单投影，内部卷标识和运营审计字段仅用于相应运营用途。

## 执行记录

- 连接同一隔离数据库，设置 `BENTO_AUTH_TEST_DATABASE_URL` 和 `BENTO_WORKSPACE_TEST_DATABASE_URL`。设置 `BENTO_TEST_PLAYWRIGHT_MODULE` 与 `BENTO_TEST_CHROMIUM` 后运行以下命令。

    ```sh
    go -C apps/bento-server test ./internal/workspace ./internal/server -run 'Test(DispositionAudit|DispositionEvidenceBrowser|RetrievalAcceptanceHTTP|DestructionRequestHTTP|PendingConfirmationCases)$' -count=1 -v
    npm run check
    ```

- 上述检查均通过。`TestDispositionAudit` 使用持久化结果夹具验证跨记录关联、HTTPS 路由、角色拒绝、成员字段裁剪及门户点击路径。原有用例分别从实际路由发起退出、取回和领取、销毁及结案，对接真实 PostgreSQL 和测试 Provider。

## HTTP 回归复核

在 `/Volumes/storage/workspace/bento-a` 从 `c81be3e0b8c081838aaac80dd836e1fe8701b55e` 建任务分支，使用仅监听回环地址的独占 PostgreSQL 17.12 容器和隔离 schema。设置 `BENTO_AUTH_TEST_DATABASE_URL` 后在基线执行：

```sh
go -C apps/bento-server test ./internal/server -run '^TestAdmissionHTTP$/^WorkspaceDisposition$' -count=1 -v
```

基线在 `admission_test.go:332` 失败，输出 `处置查询披露了 "reason-private"`。PR #102 增加了运营处置摘要 `operations[].reason`，旧断言把已授权的执行原因视为敏感字段。

修订后，完整 `TestAdmissionHTTP` 在相同隔离环境执行通过，三个子用例均运行。运营摘要分别核对退出、取回和销毁各自的执行原因。原操作 GET 回读对应状态与结果，工单编号、核验引用、文件路径、申请原因和原始回执继续受保护。普通成员访问摘要返回 `403`、查原操作返回 `404`，撤销及匿名会话返回 `401`。拒绝响应也检查敏感内容。产品代码未改动。

沿用上面的专项命令，测试环境为 Go 1.25.3、Playwright Core 1.66.0 和配套 Chromium Headless Shell（构建 1259）。初次使用本机 Chrome 159 时，`TestDispositionAudit/browser` 在普通成员导航至预期返回 `403` 的页面时抛出 `net::ERR_HTTP_RESPONSE_CODE_FAILURE`。改用配套浏览器后原用例通过，`TestDispositionEvidenceBrowser` 三个子场景及取回、销毁申请、结案用例均通过。完整 `TestAdmissionHTTP` 同批通过，`npm run check` 通过。

## 生产联验

目标环境的运营授权配置、组织工单及外部交付渠道、实际原卷与 CSI 回收、容量释放和备份保留仍须联验。开发用例的已确认存储结果来自测试回执。容量、备份和外部交接沿用独立状态。

## 2026-12-16 C 线本机回归

基线 `da707a5` 加本轮测试改动。P05 仍受阻。L4 的 SSH 登录停在交互密码提示，未核实上轮清理、当前镜像、身份、依赖和数据，未部署。派单所述 `ef664e1` 到基线的 apps 差异仅为本地 Provider 测试和门户禁用挂起时的提示。不能据此认定运行版本。

独占 PostgreSQL 17.12（私有 Unix socket、各测试独立 schema）、Go 1.25.3、测试 HTTPS 和 OIDC、Playwright Core 1.66.0 与 Chromium Headless Shell 1259。沿用上文四个环境变量。首轮 WorkspaceDisposition 对同一时刻的时区文本作全等比较失败，改为解析 RFC3339 后按 UTC 纳秒精度比较。未改产品。最终两包共七项和七个子项通过，无跳过。测试证书出现 TLS 握手告警，浏览器断言均执行。

```sh
go -C apps/bento-server test ./internal/workspace ./internal/server -run '^Test(DispositionAudit|DispositionEvidenceBrowser|RetrievalAcceptanceHTTP|DestructionRequestHTTP|PendingConfirmationCases|AdmissionHTTP|ExitRevokesImmediatelyAndRetainsAfterRelease)$' -count=1 -v
```

| 入口     | 实测与限制                                                                                                                                                 |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 取回     | 完整工单定位原 Workspace 和操作，核对授权原因、领取人和传输结果。缺工单或原因返回 400，成员 403，受理前操作表为空。外部交接仍未确认。                      |
| 销毁     | 申请人查本人结论，其他申请不串单，邻员 404。运营可见确认人、执行人和原因。缺确认或原因 400，未落销毁操作。在线删除和存储已确认时容量和备份仍可待确认。     |
| 强制撤权 | 成员提交 403，运营缺原因 400，未落退出记录。有效退出后原会话 401，运营按原操作回读执行人和原因。未给失效身份开放查询。                                     |
| 异常结案 | 缺失、错配和未确认三条浏览器路径通过。自动对账按原操作持有证据、残留与后续动作，成员仅见本人结论，运营列表对成员 403。尚未证明独立结案执行身份与授权依据。 |

沿用上文敏感字段排除断言。拒绝后查库只证明未新增相应操作。未证明所有外部副作用。历史 [BEN-10-04](BEN-10-04-DESTRUCTION-RECONCILIATION-VERIFICATION.md) 的 L4 分项对账、[#200 期限与备份](BEN-10-05-BACKUP-RETENTION-VERIFICATION.md) 的到期回执及 [BEN-11-04](BEN-11-04-CONFIRMATION-CASES-VERIFICATION.md) 的恢复结案来自不同操作，不能串为本次工单。生产工单、外部交接、CSI、容量和备份仍需联验。

私有目录 `~/.local/state/bento-c/evidence/BEN-13-04/c-da707a5-01/` 保留首轮 test 和最终 final，后者 SHA-256 为 `11c10f785c32de7a54b8d2799da1eaaefdd5611492caa5268521c172636b9667`。本机数据库已停止，临时簇移入废纸篓，未修改 L4。

同步到 `12597fc` 后复跑同一命令。门户增加不支持挂起时的重连提示，七项及七个子项仍全部通过，无跳过。原件 latest 的 SHA-256 为 `d9d62ef712ab9b7ea530454e979dca6601427e5592a0b7d1af197feca5fe5773`。该轮独占簇也已停止并移入废纸篓。

## 2026-12-16 L4 独立数据库复验

已解除上轮 SSH 阻塞。派单核准 server-007 L4 合成数据和本机浏览器。常驻目录 dev-ef664e1 的 server 与运行进程文件 SHA-256 均为 `27e7886f7ce75d8728362a9d85412d1ebb014dc932ddfc07435292f08c2758c9`，未从二进制独立确认 Git SHA。门户 HTTPS 返回 303，Keycloak 26.8.2 的 dev 配置含一个用户和一个客户端，PostgreSQL 17.11 接受连接，K3s v1.34.1+k3s1 中控制器和一个 DSH Pod 运行，已有一个 PVC。未使用常驻身份和数据。未见上轮专用容器或网络在运行。

本轮以 `cec43b9` 本机 Go 测试进程提供 HTTPS、测试 OIDC 和 Provider 夹具，沿用上节 Chromium 和命令。L4 使用独立 postgres:17（17.11，镜像 ID `sha256:82903352d6faf8f8a318bc4353d1cb1db67d4a5ff968d2799b2718e2cb00afa2`），禁用网络和 TCP，数据目录为 512 MiB tmpfs。经 SSH 将独占 Unix socket 转发至本机私有目录，两项数据库变量指向 `postgresql://postgres@/postgres?host=$r&port=5432`（将 $r 展开为本机 socket 目录）。实际运行 workspace 40.771 秒、server 60.280 秒，上表四类断言均复现，七项及七个子项通过，无跳过。未覆盖常驻门户登录和生产 Provider。复核主干 `0a204ed` 相对 `12597fc` 仅增加 BEN-13-02 告警变更及相关测试、证据，不沿用其投递结果。

服务启动时由 server.go 启动 RunConfirmationCases。confirmation_cases.go 仅在原操作不再待确认时写入结案证据、残留、后续动作和时间。TestPendingConfirmationCases 验证缺证据保持保护，恢复后按原操作结案。该路径没有人工结案请求，不能把工单接手人记作执行人。可从实现定位自动执行组件，记录本身未单列执行身份。仍待复核此项及拒绝后外部副作用覆盖范围，保留受阻。

原件 `~/.local/state/bento-c/evidence/BEN-13-04/l4-cec43b9/test` SHA-256 为 `566084f1bdf775420730dbdba42f22f969c81f1a43de3a450cf21ad035926b76`。测试后非系统且非 public 的 schema 为零，已关闭转发，停止并自动移除专用容器，删除空挂载目录。L4 仍为原五容器，门户复查 303。

## 2026-12-16 自动结案修复与拒绝后工作器复验

在 `5743b1f` 加本轮修复，按上节环境新建独占容器，沿用同一专项命令。复核主干至 `ebf14ac`，相对上节主干仅 BEN-06-03 文档变化。四类应用回归通过，待 MASTER 独立判定。

- 原表没有执行者列。新结案由自动对账组件在写入证据的同一语句记录 `closed_by`。TestPendingConfirmationCases 在不同服务实例对账后核对运营列表 `closedBy=system:confirmation-reconciler`，待确认及成员查询不返回身份。模拟旧记录缺失执行者，再次对账仍为空。标识只代表逻辑组件，不含实例或人工接手人。运营页面展示该字段，历史为空显示“未记录”。新增身份断言在 HTTP 层执行。
- TestDestructionRequestHTTP 在拒绝后、合法提交前分别推进退出停止和销毁工作器，停止、销毁准备与执行调用均为零。TestRetrievalAcceptanceHTTP 在缺原因和工单时核对卷验证计数未增加，并推进取回工作器，未调用读取或清理。配合前述查库结果，覆盖应用向测试 Provider 发出的调用。生产工单、外部交付、实际 CSI、容量及备份联验仍独立保留。

workspace 54.914 秒、server 76.740 秒，七项及七个子项通过，无跳过。原件 `~/.local/state/bento-c/evidence/BEN-13-04/l4-5743b1f/final` SHA-256 为 `c91ff11db683f779c8964d3eca4aeb37fd9c66e61c29463b075b3e62df5e24a7`。剩余自建 schema 为零，已关闭转发、移除专用容器和空目录，原五容器仍在。

## 应用功能正式验收通过

MASTER 已独立核对 `2096465`、L4 最终原件和七项及七个子项的断言，确认 BEN-13-04 应用功能通过。前述未证明的执行归属与拒绝后副作用已在应用边界补证。自动结案依原已授权操作，在相应证据满足条件后执行。`system:confirmation-reconciler` 标识逻辑执行者，不代表人工接手人或某个实例。拒绝后查库并推进工作器，受测 Provider 调用为零。生产工单、实际外部交接、生产 CSI 回收、容量及备份联验仍按生产清单执行。
