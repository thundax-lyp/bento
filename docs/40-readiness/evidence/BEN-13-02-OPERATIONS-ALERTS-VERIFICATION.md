# BEN-13-02 异常发现及响应开发联验

## 2026-12-16 应用复验

确认依赖无冲突后启动独立 postgres:17（82903352d6fa，17.11，512 MiB，单核），独立匿名卷、空 public schema、仅绑定回环接口。按下表同一夹具和断言复跑，MASTER 独立核对 34bfcf2、原件及六组开启和结案记录，确认 BEN-13-02 五类应用功能验收通过。生产 P05、K8S-P09 另验。

从 34bfcf2 用 Go 1.25.3 在本机执行 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C apps/bento-server test -c ./internal/server -o /tmp/server.test`，上传后两端 SHA-256 均为 `a86645092d343197a66fffbbf63dabf0241a30e0d5006a24d90aef1a6fd5aa5e`。在专属目录配置 BENTO_AUTH_TEST_DATABASE_URL 指向独立库，执行 `./server.test -test.run '^TestOperationsAlerts$' -test.count=1 -test.v`，12.27 秒 PASS，无跳过。

逐对核对 6 次开启和 6 次结案，Workspace、原操作、类型和开启时间一致。ID 2 为 rejection_cleared，表示拒绝解除，其余结果与下表相同。下述日志敏感标记零命中。已清理远端目录、容器和匿名卷。项目外复核件 `${EVIDENCE_ROOT}/BEN-13-02/34bfcf2/run.log` 两端 SHA-256 均为 `3abdf126ba42b2a34be204bcb9719df72f75faa348db8309e4a0d5261949c36d`。

## 2026-12-16 本机预验

从 e1a2fbe 到 34bfcf2。本机 macOS arm64、Go 1.25.3、独占 PostgreSQL 17.12，沿用下述双 handler、测试 OIDC、HTTPS、Gateway 与回环接收器。五类应用回归通过，随后在独立环境复验。初次未能连接测试主机，未确认部署或资源状态。本次临时库已停止并清理。

原件位于本次测试 `${EVIDENCE_ROOT}/BEN-13-02/e1a2fbe-b/`。按下文单测命令复跑。before.log 在新断言下报 `connection_capacity: missing or mismatched original operation`。after.log 实跑 12.14 秒通过，SHA-256 为 `9b4032eb01bd8745c5c071ccfa1f2ef1ba85317f14b17cf951d9d36a70ccff6f`。

| 告警 ID | 注入与恢复                                                       | 结案结果                                                    |
| ------- | ---------------------------------------------------------------- | ----------------------------------------------------------- |
| 1、2    | 两个 Workspace 分配拒绝达到 2，恢复后重开                        | allocation_ready、below_error_threshold，后者只表示低于阈值 |
| 3       | 代理断连 502 后恢复 204                                          | healthy_observed                                            |
| 4       | 绑定检查返回 ErrStorageUnavailable 后恢复，未用管理 API 失败替代 | healthy_observed                                            |
| 5       | 持有 4/5 SSE 达到 80% 后释放                                     | below_capacity_threshold                                    |
| 6       | 首开时间回拨 16 分钟超过 15 分钟，再确认绑定                     | confirmation_case_closed，initial_binding_recorded          |

开启和结案均由 maintainer 按 ID 回查，核对通知与详情的 Workspace、原操作 ID 和 initial_open，普通成员逐条 403。首次拒收后共享队列重试键和正文一致，未逐类重复拒收。通知和详情检查私有样本与启动票据前缀，日志检索样本、票据前缀、Cookie、Bearer、token= 和 URL 均零命中。

相比 127b374，基线更新了依赖观测排序。本次将容量告警关联到触发时该成员当前 Workspace 的原操作，与开流前数据库 ID 核对。槽按成员统计，不能还原单条连接请求，未验证切换 Workspace 时旧流重叠，未回填历史空 ID。

[BEN-11-04](BEN-11-04-CONFIRMATION-CASES-VERIFICATION.md) 在 1b53fdc 实等 15 分钟，[BEN-05-03](BEN-05-03-WRITE-FAILURE-VERIFICATION.md) 在 ef664e1 验证硬限额卷写失败。均未证明本版真实 CSI 故障至通知闭环。a839ca3 离线方案不计通过。目标渠道、核准阈值、真实 CSI、值班升级和生产 P05、K8S-P09 另验。

## 历史开发联验

使用独占测试环境，起始主干为 `fa6acc74df15bb50886e032a48587a76d0f565d9`。候选实现、测试和本证据随同一提交交付，复跑时用 `git rev-parse HEAD` 记录候选 SHA。验收对应 BEN-P05 的开发联验。

## 正常入口与投递

- 运维以已有 OIDC 登录会话访问 `GET /api/v1/maintenance/alerts`。列表按未结案优先返回最近 100 条。用通知里的 `id` 查询同一路径的 `?id=<id>` 可读取影响 Workspace、原操作 ID、操作类型与当前确认状态、结案时间和结果。待确认操作结案后可读取已有生命周期证据类型、残留项和下一步。
- 所有 Bento 副本共享 PostgreSQL 告警与出站队列。开启和结案各产生一条 JSON 通知，队列按事件顺序投递，接收者用 `Idempotency-Key` 去重。只有 2xx 才确认，失败每秒重试，禁用重定向。接收端按部署区分事件键，使用告警 ID 关联同一处置。查询权限通过共享 `maintainer` 角色即时判定。
- 在平台部署的 Secret 中配置 `BENTO_ALERT_WEBHOOK_URL`。生产用 HTTPS，回环 HTTP 用于开发联验。URL 可包含接收端专用路径或查询凭据，部署日志仅记录通用失败原因。所有副本使用相同值。启用后产生的通知进入队列，已有告警可通过运维入口和结构化日志核对。未配置时仅开放查询与结构化日志。
- `BENTO_ALERT_ALLOCATION_THRESHOLD` 默认 3，统计同一部署仍在首次分配中且 Provider 明确拒绝的不同 Workspace。重投同一 Workspace 只占一个名额。`BENTO_ALERT_CAPACITY_PERCENT` 默认 80，以正在占用的持久 Gateway 连接槽和 `BENTO_MEMBER_CONNECTION_LIMIT` 计算成员配额水位。YAML 对应 `operations.allocation_error_threshold` 和 `operations.capacity_percent`。
- 私网代理从票据换领和应用代理请求观测上游故障。存储从 Workspace Provider 绑定检查观测已绑定卷缺失、不可用或挂载失败。Kubernetes 管理 API 不可达或鉴权失败时，存储状态保持未知。正常请求重测成功后记录恢复。长期待确认沿用 `BENTO_WORKSPACE_CONFIRMATION_REMINDER_AFTER` 的时限、原操作和结案规则。
- 日志和通知仅投影告警 ID、类型、业务范围、操作 ID、时间和固定结果码。运维详情从现有生命周期视图回查。文件内容、路径、Provider 错误文本、后端地址、会话凭据和内部访问令牌均不进入诊断投影。

## 隔离演练

本机 macOS arm64、Go 1.25.3、独占 PostgreSQL 17.12（回环 58083）。测试使用两个 Bento handler 副本、测试 OIDC issuer、独立 Workspace Provider 故障夹具、真实 HTTPS 门户与 Gateway 转发、回环 webhook 接收器。每轮在独立测试 schema 中执行。

| 独立状态或故障   | 实际判据                                                                                                                       |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| 首次分配拒绝增加 | 两位成员各走正常 Open，分别收到 Workspace 和原操作对应的开启告警。恢复 Provider 后通过 Open 与状态查询完成分配，收到结案。     |
| 连接槽逼近上限   | 从正常票据换领进入 Gateway，持有 4/5 条 SSE，收到该 Workspace 告警。释放连接后收到低于阈值的结案。                             |
| 私网代理不可用   | 上游在 HTTP 请求上断开连接，Gateway 返回 502，告警定位原 Workspace。下一次代理请求成功后结案。                                 |
| 存储不可用       | 对已绑定 Workspace 注入 Provider 卷不可用，走正常状态查询触发告警。恢复原绑定并查询后，返回已观测健康。                        |
| 操作长期待确认   | 正常 Open 保持未确认，将受理时间调到 16 分钟前。现有工作器产生待确认记录，通知关联原操作。确认绑定后收到结案，并回查绑定证据。 |

接收端先返回 503，下一次请求以同一事件键和内容重投。查阅告警详情、拒绝普通成员和运营角色、撤销运维角色对存量会话生效均通过。测试对告警及详情检查故障夹具、内部启动令牌和后端 URL，另检查运行日志和 webhook 响应体的敏感标记。

## 复跑与目标环境门禁

```sh
export BENTO_AUTH_TEST_DATABASE_URL='postgres://postgres@127.0.0.1:58083/postgres?sslmode=disable'
go -C apps/bento-server test ./internal/server -run '^TestOperationsAlerts$' -count=1 -v
BENTO_WORKSPACE_TEST_DATABASE_URL="$BENTO_AUTH_TEST_DATABASE_URL" \
  BENTO_GATEWAY_TEST_DATABASE_URL="$BENTO_AUTH_TEST_DATABASE_URL" \
  go -C apps/bento-server test ./internal/{server,gateway,workspace,environment} -count=1
npm run check
```

生产值班接收端、投递和升级时限、实际 CSI 故障及资源基线、目标私网拓扑、工单联动和留存策略须在 [Kubernetes P09](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p09-滚动升级运营告警与维护) 联验。当前代理与存储告警来自请求观测，容量水位覆盖 Bento Gateway 持久连接配额。

完整 PostgreSQL 回归中，`TestAdmissionHTTP/WorkspaceDisposition` 在旧销毁夹具中失败。用起始 SHA 对本次 Go 改动做只读源文件覆盖后，独立执行 `go test ./internal/server -run '^TestAdmissionHTTP$' -count=1` 复现相同的销毁储存回收状态断言。其余隔离回归用 `-skip '^TestAdmissionHTTP$'` 复跑。

## 2026-12-16 旧版容量告警回查

基于 `4a3f2f6cff3fcf5b443879a9302eb70414eb1dbd` 的本次增量回归通过。四条长连接建立后，将未结告警的操作编号置空以模拟旧版记录。释放连接后，按告警编号查到原操作及结案结果。已结案历史和此前投递的消息未改写。

使用独占空白 PostgreSQL 17.12 测试库，配置 `BENTO_AUTH_TEST_DATABASE_URL`，确认专项执行且无跳过。

```sh
go -C apps/bento-server test -race -count=1 -v -run '^(TestOperationsAlerts)$' ./internal/server
```
