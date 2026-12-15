# BEN-09-04 退出中的活动连接、首次分配和后端失联

变更基线为 `b8263f2`（含 #49）。实验使用隔离 PostgreSQL、Chromium、回环 HTTPS、签名测试 OIDC 和可控上游。测试结束后回收数据库与临时资源。

## 版本与验证条件

保存记录的 [PR #52](https://github.com/thundax-lyp/bento/pull/52) 最终候选为 [`87917271df0c`](https://github.com/thundax-lyp/bento/commit/87917271df0c51f34ad81bdcea6139a895b690c6)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 实验步骤

在仓库根目录执行下列命令。先启动专用 PostgreSQL 17，创建一个空数据库。每次浏览器运行使用空数据库，以免前次的测试 OIDC 发行方和成员数据干扰。

```sh
export BENTO_AUTH_TEST_DATABASE_URL='<isolated PostgreSQL DSN>'
export BENTO_TEST_PLAYWRIGHT_MODULE='<absolute path to playwright-core/index.mjs>'
export BENTO_TEST_CHROMIUM='<absolute path to Chromium executable>'
go -C apps/bento-server test -race -count=1 -v -run '^TestWorkspaceExitBrowser$' ./internal/server
go -C apps/bento-server test -count=1 -v -run '^TestKubernetesInspectStopBindingWithoutDSHReadiness$' ./internal/environment
npm run check
```

[浏览器入口](../../../apps/bento-server/internal/server/exit_browser_test.go)启动实际 Bento 路由、Gateway 和退出工作器。[操作脚本](../../../scripts/acceptance/operations-exit.mjs)从成员打开入口和运营处置页面发起操作。浏览器输出活动成员和迟到分配场景的退出操作 ID，Go 测试用数据库记录对应原绑定、停止操作和分配次数。

## 验收结果

| 场景                | 证据                                                                                                                                                                   |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 活动连接期间退出    | 流式响应已开始。运营受理退出后，上游观察到请求取消，旧 Gateway、门户和 Workspace 会话均返回 `401`，同一成员重新登录返回 `403`。                                        |
| 停止结果未知        | 故障注入后，运营页面显示「退出清理待确认」。有正式销毁确认的销毁请求与合法取回请求均返回 `409`。                                                                       |
| 首次打开与退出重叠  | 初始分配已受理，打开回执与后端绑定尚未可见时，从运营页面受理退出。旧会话无法获取 Workspace、重投打开或轮询原打开操作，替身 Provider 每个成员仅收到一次分配。           |
| 迟到实例及恢复      | 后端恢复查询后返回原分配的未就绪实例。退出工作器使用数据库记录的原退出停止操作、实例、版本和卷。停止返回错误时保持待确认，可信释放后同一操作进入保留。                 |
| Kubernetes 绑定识别 | [适配器测试](../../../apps/bento-server/internal/environment/stop_binding_test.go)断言已调度但未就绪的 Pod 可识别为停止目标，归属及卷须匹配。应用访问仍要求 DSH 就绪。 |

该轮替身测试结束时，目标环境验收仍受阻。Chromium 使用真实 Gateway 活动连接，后端失联和恢复使用可控替身，Kubernetes 适配器使用 API 响应夹具。目标 P03 仍需在目标 HTTPS、Kubernetes、运行时和 CSI 上执行同样的时间线，记录原 Pod UID、PVC/PV、运行时退出和写入权回收凭证。

## 历史验收记录

2026-12-10，BEN-09-04 在隔离 PostgreSQL 17、签名测试 OIDC 和 Chromium 上通过正常入口回归。运营退出关闭实际 Gateway 活动流，旧会话和入口返回 `401`。停止结果未知时显示「退出清理待确认」，取回和销毁均返回 `409`。首次打开的响应在途时受理退出，迟到的未就绪实例归入原退出操作，后续打开和轮询未触发新分配。恢复后仅在原绑定确认释放时进入保留。浏览器场景使用 Provider 替身注入失联及恢复，Kubernetes 适配器另核对了未就绪 Pod 的原绑定识别。目标 Kubernetes、运行时及 CSI 的 P03 全量故障实测待完成。

2026-12-11，隔离 Chromium 回归按当前接口核对写入权未知场景的销毁行为。有效销毁请求返回 `202` 并加锁，退出仍待确认，旧写入权确认回收前工作器未固定删除目标或调用删除。锁定后禁止取回和重开。独立成员继续验证活动流撤销、退出后取回及迟到分配和恢复。环境和删除证据边界见 [BEN-10-03 浏览器回归](BEN-10-03-DESTRUCTION-PROTECTION-VERIFICATION.md#b-checkout-浏览器回归)。

## 2026-12-11 server-007 隔离双 K3s 联验

本轮在 C 线从 `fd18a34ce8030c8021897d2bf0f3cf889202aa66` 构建 Bento Server 与 `hostpath-fence`，两套 K3s 均为 `v1.34.1+k3s1`，分别使用独占数据卷和 Pod、Service 网段。通过回环 `127.0.0.1:18084` 上的实际 HTTPS 门户、Keycloak `26.8.2` 和浏览器登录同款的授权码流程访问。curl 校验证书并保存短期会话，实际 Gateway 转发测试应用的 SSE。绑定、关停和凭证读取使用 Kubernetes Provider，状态由 PostgreSQL 17 持久化，原卷由 HostPath CSI `v1.17.1` 提供。应用使用能完成 Gateway 握手和发送 SSE 的测试镜像。

| 场景                         | 现场观察                                                                                                                                                                                                                                                                                                                                                                               |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 活动连接退出                 | Alice 的实际 SSE 已收到数据，运营退出返回 `202` 后连接立即中断。旧环境会话、新访问和重开返回 `401`，已签发未兑换的旧票据返回 `404`。节点回执到达前取回返回 `409`，到达后同一退出记录进入 `retained`。原 PVC/PV UID 和文件摘要一致。原幂等键重投返回同一退出 ID。                                                                                                                       |
| 首次打开与退出并发           | 在本轮独立沙盒节点暂缓调度，Bob 的首次打开已返回 `202`，原 Pod 已创建但还未调度，数据库尚无实例绑定。退出受理后，旧会话查询、轮询原打开操作、访问和重复打开均返回 `401`。恢复调度后，原分配键、Pod UID 与 PVC/PV UID 归入该退出关联的关停记录。                                                                                                                                        |
| 写入权未知时销毁             | Carol 的有效销毁请求返回 `202`，立即锁定并显示 `pendingChecks: ["write_release"]`。同键重投返回同一操作，工作器重试后仍未固定删除目标。取回返回 `409`，数据库无取回操作，Kubernetes 审计无 PVC 删除，原卷和标记摘要保持。                                                                                                                                                              |
| 未观察到挂载即关停           | 首次 Bob 试验中，Pod 调度后即被关停，事件有卷附加，未见节点挂载。节点观察器报告 `original CSI unpublish is unconfirmed`。原退出仍待确认，原 Pod UID 已归入关停记录。此时间线中保留数据，未观察到退出进入保留。                                                                                                                                                                         |
| 迟到的原绑定在可信释放后继续 | 新测试数据库中的 Bob 复跑只暂缓 Kubernetes Provider 对该轮 Sandbox 提交 `Suspended`。原 Pod 完成分配和 CSI 挂载，原退出仍待确认且取回返回 `409`。解除这条临时规则后，工作器通过原关停记录停止同一 Pod。匹配原绑定的 CRI/CSI 回执到达后，同一退出 ID `817d1982-9b87-42bb-b3af-4b07d64d3987` 进入 `retained`。只有一条原打开记录，重开、取回、销毁记录均为零，原 PVC/PV 和文件摘要一致。 |

### 复跑与证据

原件在 `server-007:/home/ser-zj/bento-dev/bento-l4/ben0904-fd18a34/`。部署复用 [C 线双 K3s 拓扑](BEN-10-02-DESTRUCTION-BINDING-VERIFICATION.md#复跑与证据)，更换独占资源前缀、网段、证书和合成账号。复跑使用新数据库，通过 `scenario.mjs` 检查活动流与未挂载关停，通过 `destruction-wait.mjs` 单独观察写入权未知时的销毁受理与工作器重试，通过 `late-mounted.mjs` 验证原绑定挂载后的恢复。运行时使用 `BEN0904_DATABASE=<对应隔离数据库> node <脚本>`，每轮先核对 HTTPS、节点和存储状态。Carol 的销毁测试保留等待状态至环境清理。

- `evidence/scenario-04.jsonl`、`scenario-05.jsonl`、`scenario-06.jsonl` 连续记录同一数据库中 Alice 的打开、退出和回执回读，以及首次 Bob 的迟到绑定。中途修正了取证脚本的数据库选择和回执输出读取。原现场状态连续保留。
- `evidence/late-mounted-02.jsonl`、`destruction-wait.jsonl` 记录有界复跑和销毁等待。原 Pod/PVC/PV 快照、两份可信回执、首次 Bob 观察器日志、PVC 删除审计及两库生命周期表导出均在 `evidence/`。
- `sha256sum -c --quiet evidence/SHA256SUMS` 通过，清单摘要为 `dd38325ea1682432cb620f328a63139b4646c60ab454df79049549a653371339`。清理回读见 `evidence/cleanup.log`，C 线 `18084` 已释放。

活动连接、迟到原分配接管、写入权未知的保护，以及有可信释放回执后的原操作恢复，在核准隔离条件下通过。生产 P03 仍受阻，具体余项包括未挂载即关停的可信释放、目标 CSI 与原生 DSH、后端网络失联以及多副本撤权。

## 2026-12-15 A 线双副本复验

### 被测版本与边界

- `origin/main` 与本地基线均为 `999ebadadba76a5d816179e4c1e984a46a79be6d`。实际构建包还包含任务分支工作区的 `server.patch`（SHA-256 `323b685a077bdd35fa37cffa385913b2c834542aee7c73e4ea6342b3cf551e07`，含新增测试），未提交。服务二进制 SHA-256 为 `20d4dfbaf1238901eccaade30acb38a3c054bae1954f4ec71be1b2570bf64a03`。
- server-007 的 bento-l2 入口 18082 已滚动部署。常驻两副本与隔离验收两副本均 Ready，镜像 ID 均为 `sha256:e8b8ad0c0d85ea9ab4c1f9c64473a22393f9d59e311418edd58d58b1e334d08d`。验收使用独立 PostgreSQL 17 数据库、五个新成员、Keycloak 26.8.2、Chromium 与按副本定向的 HTTPS 入口。平台与沙盒各一个单节点 K3s v1.34.1+k3s1 集群，CSI HostPath v1.17.1，原生 DSH 0.2.2-rc.5，实例镜像 ID 为 `sha256:2114a0328779d5a1e1d0d8e80a354dd43fd7ba60cefcec2c2e3ec959502ecc29`。
- 本地 PostgreSQL 下执行 Workspace 包 `go test -race -count=1`、配置与 Kubernetes 绑定相关测试和 Chromium 退出测试。已执行项通过，需额外 Kubernetes 配置的用例跳过。普通关停、错误 Pod 身份、仅边车启动、启动探针通过但未 Ready、截止点到期均有回归覆盖。

### 操作与结果

两路分别在首次打开受理后立即退出，无额外暂停规则。打开和退出均返回 202，退出后每路三项请求均返回 401，同键重放沿用原退出。工作器等待原 Pod 的 dsh 启动探针，独立观察器核对原实例与卷后发布回执。下表为同一日 UTC 时刻，精度至毫秒。

| Workspace                              | 原 Pod UID                             | 退出生效     | CSI 发布     | CSI 卸载     | 写入权确认   |
| -------------------------------------- | -------------------------------------- | ------------ | ------------ | ------------ | ------------ |
| `196418e6-dd9b-46cc-a023-df891ecf1e6a` | `8d47c3c4-f30b-4dbe-8a18-c673ccd93406` | 03:09:04.819 | 03:09:05.666 | 03:09:21.725 | 03:09:27.560 |
| `05c21ace-c2d4-4327-a291-6c27f2577d77` | `41658fa4-8315-4e0d-8d6d-52011a1dc0dc` | 03:09:11.035 | 03:09:15.882 | 03:09:32.080 | 03:09:38.957 |

销毁等待用独立样本 `ef5ffde2-8868-4b7e-a2e0-d4aca9fd5dbe`，完成成员申请和运营确认后退出。暂不发布回执，两次销毁受理均指向 `84cd20de-261b-4189-87c7-dd46ab97b90a`，待查项为 `write_release`，取回返回 409。数据库中删除目标和在线删除时间均为空。

活动样本 `46f7a764-2aae-4bb2-a5b9-8de1fc1e272b` 在两个网关副本各建立一条 DSH WebSocket。对照成员独立上传和读回 PDF。退出 `9a1f3e92-d3dc-409e-8931-522b67a8eb5b` 后，目标连接距生效时刻约 24 ms 和 346 ms 断开，旧页面请求和刷新均为 401。对照连接仍存活，请求 200 且文件摘要未变。目标原卷文件在退出前后采样摘要一致，回执前取回 409。

目标关停 `f099c513-f9a4-4bba-bde1-8c326ff3c9dd` 收到匹配回执后，运营取回 `baa4246f-fb5c-444b-8eae-f25e89b2b252` 返回 202，最终为 `extracted`、`cleanup=confirmed`。领取返回 200，SHA-256 为 `9f853e8664a69cb8fd94776e0f925fcb9760efab700b96800043ce9b0b369628`，与原卷一致。

最后将对照样本用于后端失联。仅对验收副本阻断沙盒管理 API，两个副本均从可读变为连接失败。原 Pod `c4ca87ec-ceb9-46f7-8535-95530c7d1888` 仍 Ready，退出受理后读和重开均为 401。7 秒后仍为 `pending_confirmation`，待查 `write_release`。撤销网络策略后，两个副本均恢复访问。观察器两次拒绝尚未暂停的实例，随后发布匹配回执。运营回读原退出 `a47f1833-4c02-4cc4-989f-18819115e18b` 与前三个样本均为 `succeeded/retained`，写入权已确认释放。此时第五个样本仍处于销毁锁定，写入权未确认。

### 复跑与判据

原件位于 `server-007:~/bento-dev/bento-l2/acceptance-base-20261214/exit0904-999ebad/`。仅在新隔离库、专用账号及独立资源名前缀下复跑，更新脚本中的成员、Workspace、Pod 和入口映射。禁止对存量成员复用故障或销毁操作。

1. 用上述基线和补丁构建，核对 `hash`、`image` 与部署回读。运行 `run.sh admit` 后，分别执行 `trial.sh open 1` 和 `trial.sh second 2`。按 `late-*.log`、Pod UID、CSI 调用与关停记录核对上表顺序。
2. 用 `run.sh pair`、`run.sh session` 预置原卷与对照数据，核对两个连接归属、断开时间和拒绝码。用 `run.sh waitlock` 在独立空卷上检查销毁等待，取证见 `lock.snapshot`。
3. 运行针对原 Workspace 的 `target-fence.mjs` 后执行 `run.sh restore`。按 `outage.sh` 的限定选择器验证管理 API 失联并恢复，再执行 `peer-fence.mjs` 和 `check.sh`。对照 `verify-*.log`、`final.snapshot`、`receipts.log`，逐一核对关停操作、实例、绑定版本、卷、运行时停止与存储隔离。未确认前禁止进入实际删除。

**BEN-09-04 功能验收通过**。依据为本轮 A 线双副本实测。45 秒窗口仅限制等待启动探针的时间。永久无法挂载、缺少 CSI 卸载记录时仍保留待确认。目标 CSI、多节点故障域和始终未挂载时的可信隔离证据由 [BEN-P03](../CURRENT-READINESS.md#ben-p03-退出验收) 单独跟踪。不得用等待超时或 Pod 消失代替回执。

### 归档与清理

五个 Workspace 各有一条首次打开记录，重开记录共零条。销毁等待取证完成后，专用空卷收到匹配回执才生成删除目标，见 `release.snapshot`、`all-receipts.log`。清理前在线删除时间仍为空，环境拆除不计入产品删除完成。五份回执的运行时停止与存储隔离均为真。

`audit/deploy.log`、`audit/second.log` 记录两路时序，`audit/witness.log` 记录副本连接归属和原卷文件摘要，`audit/recovery.log` 记录故障前后回读。观测脚本对已停止 Pod 的最后一次采样失败，仅用停止前的有效摘要比较。临时账号、验收部署、隔离库和五组测试沙盒及卷已清理，常驻服务 2/2 Ready，见 `cleanup.log` 和 `audit/teardown.log`。在原件目录执行 `sha256sum -c --quiet SHA256SUMS`，59 项通过，清单 SHA-256 为 `41265fc29afcc06888259ed44a0d7b329adf3f2f6efaf96a99180e35cb7d8d1a`。
