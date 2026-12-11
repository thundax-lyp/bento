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
