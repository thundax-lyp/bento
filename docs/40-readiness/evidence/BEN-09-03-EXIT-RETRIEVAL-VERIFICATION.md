# BEN-09-03 正常退出与授权取回联合验收

30 天测试策略覆盖正常退出和授权取回。服务端写完响应不代表领取人已确认收件。短保留实验见 [BEN-A03](BEN-A03-EXIT-VERIFICATION.md)。相关 PR [#171](https://github.com/thundax-lyp/bento/pull/171)。

## 2026-12-14 C 线 A03 正常退出与 P03 单项等效联验

**BEN-09-03 在核准范围通过。** 起始基线 `c6b479149a689b1d7abc01ee1c92a8ea9e8f28d0`。在 C 线执行 `git diff 9a2275c HEAD -- apps deploy/kubernetes/retrieval` 为空。使用受控主机的 l4 独立双 K3s、独立数据库和 Keycloak，入口为 HTTPS 18084。退出生效起保留 30 天，按测试工单核验领取人并限定单个文件。此次核准仅适用于 BEN-09-03。真实组织交接、生产策略发布及其他行的备份、销毁和到期处置仍须单独取证。

12 月 11 日的 11 项正常轮证据可对照当时的撤权、断连、停止写入、原卷及取回结果。其 Server、DSH 导入实现、环境和一小时期限都与本轮不同，不能证明本轮通过。两分钟短保留轮仅证明当时的到期行为。旧脚本会复制会话并发送旧票据，本轮只从正常页面及持久状态核对撤权。

本地首次未设置数据库时退出测试跳过。改用隔离 PostgreSQL 17.12，设置 `BENTO_WORKSPACE_TEST_DATABASE_URL` 后执行 `go -C apps/bento-server test -count=1 -v ./internal/workspace -run '^TestExit'`，立即撤权与释放后保留、待重开不能误判保留、迟到初始绑定协调三项均通过。

### 取回授权的判据与复验

现场普通成员无入口且运营页面返回 403，数据库仅 operator 持有运营角色。服务端另由[取回处理器](../../../apps/bento-server/internal/workspace/retrieval.go)先检查运营角色，受理事务内再用 [RequireOperator](../../../apps/bento-server/internal/workspace/roles.go) 复核。对比旧轮 `c80e403` 与本轮，两个文件及 internal/auth 无差异，http.go 有其他改动，未改变取回路由注册。下文旧轮普通成员提交 403 且无记录只作为同一权限逻辑的历史佐证。

在本轮代码和另一空白 PostgreSQL 17.12 上执行 `go -C apps/bento-server test -count=1 -v ./internal/workspace -run '^TestRetrievalAcceptanceHTTP$'`，实跑通过。[HTTP 回归](../../../apps/bento-server/internal/workspace/retrieval_test.go)使用独立合成身份和 Provider 替身，普通成员提交取回、领取及查领取审计均为 403，不合格申请未进入 Provider。现场运营受理、Job 及领取证据见下文。未在现场额外构造普通成员的取回请求。

### 运行版本与复跑

执行期间快进到 `d95ff4138b2e1bbc8c2441e616c73d3aea7fb855`，#170 仅改 BEN-05-08 相关文档，复核 apps 和 deploy 无变化。双 Server 构建提交 `9a2275c6f4c3245de88787142692195c13ddcc3f`，两副本镜像 ID 前缀 `f7e6db83ad0b`，运行文件 SHA-256 均为 `50dddd79dca04038b935995b258646c61a7ab8f925aaf745b78db518a3f792d2`。两原生 DSH 0.2.2-rc.5 使用 #159 的 `29d50360d269224b7d2e6af6174ff0f1235e21f6`，镜像 ID 前缀 `939f43c333b0`，进程、PDF client、host 摘要前缀依次为 `bc17c508ffee`、`78e70b894a01`、`26933292fd5b`。后两项与仓库相符。K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、Keycloak 26.8.2、PostgreSQL 17.11、Chromium 160.0.8195.19。使用独立数据库、realm、临时身份、RWOP 原卷、Immediate、Retain 和 720h。仅运营身份具有 operator 角色。

受控归档在受控主机的 `$RUN_ROOT/ben0903/evidence/`。在该目录执行 `sha256sum SHA256SUMS`，应为 `f8da702d2e11e57d4eb739a95d9dd63756768158df82b1d72ec8af1de12c6f81`，再执行 `sha256sum -c SHA256SUMS --quiet`，本次 24 项通过。查阅 `browser.jsonl`、`before.*`、`pending`、`fence`、`release`、`match`、`ticket`、`job`、`after.*`。浏览器记录移除了 DSH 会话编号。

1. 按[退出条件](../../10-requirements/BENTO-REQUIREMENTS.md#ben-09-成员准入与退出)及下文 Runner 条件新建隔离双集群。远端本次依次执行 `bash start.sh`、`bash bootstrap.sh`、`bash airgap.sh`、`bash services.sh`。首次 bootstrap 未等到节点注册，确认尚未生成集群记录后重试成功。入口就绪前探测一次 502，就绪后 HTTPS 根路径 303。勿在已有环境重跑初始化。
2. 在全新本地目录使用归档 `run.mjs`、`sample.pdf`、本次仓库 scripts 和 node_modules，配置新临时身份来源、对应 CA 及入口证书、指向隔离入口的本地 CONNECT 代理 28084。替换脚本中的临时目录和工单引用，确保不存在三个继续标记。执行 `node run.mjs`，通过 Keycloak 表单登录。打开时两人均等待 DSH 就绪后从门户重试，未验首次启动可靠性。使用[原生 PDF 导入和读回](../../../scripts/acceptance/ben-a02-lifecycle.mjs)核对不同文件。按脚本在每个确认点最多等待 600 秒。
3. 在远端执行 `node snapshot.mjs`，用只读事务执行 `state.sql`，并查询 `extra.sql`。核对确认框、目标、两条活动连接后本地执行 `touch confirmed`。核对退出记录并执行 `node observe.mjs fence <退出成员的 Workspace ID>`，由独立观察器按持久关闭目标观测并发布真实回执。用 `valid.sql` 和关闭记录复核后执行 `touch released`。按 `node verify.mjs <同一 Workspace ID>` 比对测试领取人、准入主体和角色，逐项核实测试工单和唯一文件后执行 `touch ticket`。只领取并校验内容，不登记外部交接。最后重复资源和数据库快照。

### 实测结果（UTC）

- 两个原生 WebSocket 均为 101 且双向收发。两个普通成员运营入口均不可见，页面请求 403，运营为 200。确认框列出 alice、Workspace `0e8ab04b-9aed-4933-bf60-ba4ff687cd0f`、撤权、断连、停写和保留影响。确认返回 202，退出 `31eea4a1-df49-4545-9193-6610a27285b2` 为 revoked、closing、pending_confirmation，写入权尚未确认释放。
- 09:16:05.460 浏览器观测原连接关闭，原门户正常刷新后登录回调 403。有效登录会话从 1 降至 0。仍有一条尚未到期的网关记录，关联有效会话且未撤权的授权为 0，对照为 1。没有复制或重放会话。普通成员对取回 API 的直接拒绝仅有历史证据，本次按正常运营入口验证角色限制。
- 关闭 `08b7ee3e-b950-4716-8a4d-96ab34ac5551` 关联原 Pod `3e494ada`、原 Sandbox `34221f26` 和卷。09:16:18 生成回执 `fence-8ee5ccfe95232e24fb4307e9f4aa2a6b5cc50b8d0bd4aac0`，09:16:20.853191 关闭成功。原 Pod 消失，门户显示已撤权、旧写入权回收已确认、保留中和组织工单。生效于 2026-12-14 09:16:02.863897，截止 2027-01-13 09:16:02.863897，数据库相差 30 天，未等待实际到期。
- 测试工单为 `BEN-09-03-` 加上述 Workspace ID，领取人引用 `verified-alice-0e8ab04b` 对应 Keycloak 主体前缀 `f429a8ec`。operator 仅授权原 PDF，返回 202。取回 `18c96fc7-6693-40d2-94ed-63f03b155d2f` 持久关联退出、关闭、操作者、工单、文件及原 PVC/PV `1727fb4c-4599-4cb9-b993-38d34f4baa4e/b8b77232-047a-4b2a-b081-ff1b191210f4`。Job `0a695b81` 只读挂载原 PVC，最终 extracted、清理 confirmed，Job 和取回 Pod 已消失。原卷仍 Bound。导入、读回、提取和浏览器领取均为 374 字节，SHA-256 为 `21554ea44a37103393db1d94b3780d426a33f9bb26e4b32c11f17b8570387f88`。领取审计 `c1c64585-f1b4-4cc1-84f6-3c4b5674cd46` 为 `server_write_completed`，外部交接未确认。
- bob 的 Workspace、Sandbox、Pod、PVC/PV 和连接保持不变，领取后仍通过原连接所在页面读回 374 字节，前后 SHA-256 均为 `e7537818a19511f60ad6769d8df572d22e16be1f8181016ad373e6e08ef7d86f`。以上不覆盖生产备份还原和 BEN-09-06 的实际对外交付。

## 2026-12-11 核准 MVP 目标

17:14:47–17:16:53（北京时间），浏览器从真实 Keycloak 进入受信 HTTPS 门户，BEN-09-03 正常轮 11 项断言通过。Bento Server 从 `c80e40301d4f1c04d3cf2b472a4a5f1bcf2a5ef1` 构建，两个 Server 副本部署在平台 K3s，另一个 K3s 运行 Sandbox Controller。两个集群的 `kube-system` UID 各自独立。使用 Keycloak 26.8.2、PostgreSQL 17.11、K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、原生 DSH 0.2.2-rc.5 和 Chrome Headless Shell 160.0.8195.19。两个成员各用 1 GiB `ReadWriteOncePod` 原卷，StorageClass 为 `Immediate` 和 `Retain`，正常轮保留期为 1 小时。

本轮使用受控主机的 l3 独占 Docker 网段、运行目录和回环入口 `127.0.0.1:18083`。Bento Server 与浏览器信任本轮 CA。准备轮遇到 Keycloak 测试账号缺少邮箱而停在资料补全页，补齐资料后正常登录。早期浏览器轮的 DSH 资源请求出现 `401`，提高平台副本的 CPU 限额至 1.8 核并将绑定查询时限设为 45 秒后，两个原生 WebSocket 均成功建立。正常轮与短保留轮的准备阶段均曾遇到 PDF 读回 `502`，在原 Workspace 上重新从门户进入后通过。该 `502` 的根因尚未定位。

| 检查                     | 现场结果                                                                                                                                                                                                                                                                                              |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 正常退出与访问撤销       | 两位受邀成员的原生 WebSocket 均为 `101`，各自写入并读回同一份测试 PDF。运营确认退出返回 `202`，原操作先显示 `pending_confirmation`。旧门户会话、未兑换票据、旧环境入口和重新登录分别返回 `401`、`404`、`401`、`403`。退出由 `addr-08` 上的 Server 受理，`addr-07` 上的原 WebSocket 在 600 ms 内关闭。 |
| 停止、原卷与可见保留状态 | `k3s-cri/hostpath-csi` 回执关联原 Pod、关闭操作和原卷。门户显示已确认回收旧写入权、保留中、截止 18:16:08（北京时间）及组织工单渠道。原 PVC/PV UID 保持不变，独立 Pod 只读挂载后读回 589 字节，SHA-256 与写入前一致。对照成员保持原 Workspace、Pod、PVC/PV、WebSocket 和 PDF。                         |
| 角色、审计与领取         | 活跃普通成员提交取回返回 `403`，数据库无取回记录。授权运营提交单文件授权返回 `202`，原退出、关闭、原卷、工单和操作者在同一持久记录中关联。受限 Runner 完成原卷提取和清理，浏览器领取的 589 字节摘要一致，审计为 `server_write_completed`。                                                            |

- Workspace · `b44f070b-add2-40f7-9d77-7da6cd7eedbd`
- 原 PVC/PV UID · `57ef6dfa-4cbb-4dfd-b028-420e4128b970` / `49e961bb-73a9-4002-9db3-1bf3c7f43458`
- 退出 / 关闭操作 · `06c4511a-a705-488c-b07c-938803cfb63c` / `49e4f084-b51d-4ec4-914a-9e3c6b117174`
- 取回操作 / 领取审计 · `0f6ac2b9-1f72-4e58-b48b-993d2fd62aac` / `97e5051a-a554-4305-9a01-0d60cfb8994b`
- PDF SHA-256 · `0f3532d1a35757210ffc8a996a664de736aece393ed2ca1d20860ba8ed1a17cf`
- `normal-05.json` SHA-256 · `8574347bfc6b1da074e2e5de95cdbcd5ce2e3b2c815bfe29ab0f837c56bbec3c`

独立短保留轮使用另一组成员、运营身份与 Workspace，12 项断言通过。退出于 17:20:28.093593 生效，取回于 17:20:47.766985 受理，运营在 17:21:04.498456 完成领取。17:22:28.093593 到期，17:22:29.389 回读到 `retention_expired`，门户隐藏取回入口，运营以新幂等键申请返回 `409`，数据库仍只有到期前的取回操作。到期后另行回读，原 PVC 和 PV 仍为 `Bound`，取回 Job 和 Pod 均已清理。以上时间为北京时间。

- 短保留退出 · `f610432b-0b17-47cb-8682-0f9192af28a7`
- 短保留原 PVC/PV UID · `fecc5412-e601-467d-b984-936a2232d9cd` / `0b3b77c6-d6b0-472b-ae15-1dbd2c6ae7a4`
- `short-02.json` SHA-256 · `401a62851f57ccf74e490e684ef0efc634bdd8ce21469b9fe5c3b6a99d21707a`

两轮浏览器证据、入口记录及原卷回读的归档位置为受控主机的 `$RUN_ROOT/evidence/ben-09-03-mvp-c80e403/`，可用 `sha256sum -c SHA256SUMS --quiet` 核对。

BEN-09-03 在核准 MVP 环境通过。BEN-09-06 的组织对外交付、BEN-10 的销毁与生产期限、生产运营策略仍需各自取证。

## 核准 MVP 环境的复跑入口

在受控主机的 B 线独占目录和回环端口部署两套 K3s，平台集群运行 Bento Server 和 HTTPS 入口，沙盒集群运行 Agent Sandbox、原生 DSH 与 HostPath CSI。使用真实 Keycloak 的独立 realm、独立 PostgreSQL 和测试 CA。门户与环境子域使用同一 HTTPS 站点。正常浏览器入口使用 Keycloak 表单账号，平台通过专用 Provider 身份访问沙盒 API。按下文启用受限取回 Runner、原卷观察和数据库只读审计。

使用[退出配置示例](../../../scripts/acceptance/ben-a03-exit.example.json)配置正式门户地址、Keycloak 地址、登录表单和三名独立测试身份。配置 `operationsExit.retrieval.actorId` 和 `auditCommand`，在保存凭据的外部环境中运行：

```sh
node scripts/acceptance/ben-a01.mjs --operations-exit "$BENTO_A03_BROWSER_CONFIG" "$BENTO_A03_EVIDENCE"
```

短保留样本使用另一组成员、运营身份及 Workspace，设置 `BENTO_WORKSPACE_RETENTION=120s` 和 `operationsExit.retrieval.verifyExpiry=true`。脚本在保留期内完成取回与领取，随后等待该退出记录的实际截止时间，核对门户撤下取回入口、新授权请求返回 `409`，并确认数据库只保留到期前的取回操作。

## 复跑条件

从 [BEN-A03 退出联验](BEN-A03-EXIT-VERIFICATION.md#实验步骤与复跑入口) 准备独占 K3s、PostgreSQL、签名测试 OIDC、HTTPS 和原生 DSH。使用独立账号和新数据库。将保留测试卷的 StorageClass 配置为 `ReadWriteOncePod`、`Immediate` 和 `Retain`。保留验证结束后按本轮基础设施归属清理。

1. 启用[取回 Runner 权限、准入和网络策略](../../../deploy/kubernetes/retrieval/kustomization.yaml)。用 `bento-retrieval` ServiceAccount 签发独立 Runner kubeconfig。设置 `BENTO_RETRIEVAL_KUBECONFIG`、`BENTO_RETRIEVAL_KUBE_CONTEXT` 和 `BENTO_RETRIEVAL_IMAGE`。阅读器镜像须提供 `sh`、`sleep`、`awk`、支持 `-e --` 的 `realpath` 和 `cat`。Go 浏览器入口核对实际 Runner 身份。
2. 给退出观察配置引用的数据库身份授予四张表的只读查询权限，分别是 `workspace_member_exit`、`workspace_close_operation`、`workspace_retrieval_operation` 与 `workspace_retrieval_claim`。观察命令也将 PostgreSQL 会话设为只读。
3. 复制[退出配置示例](../../../scripts/acceptance/ben-a03-exit.example.json)，把下列字段加入 `operationsExit`。外部配置路径应为绝对路径。Go 入口的运营身份是 `ben-a03-operator`。

    ```json
    {
        "retrieval": {
            "actorId": "ben-a03-operator",
            "auditCommand": [
                "node",
                "scripts/acceptance/ben-a03-kubernetes.mjs",
                "/absolute/path/to/exit-kubernetes.json",
                "retrieval-audit"
            ]
        }
    }
    ```

4. 从指定 checkout 的仓库根目录运行 `go -C apps/bento-server test -run '^TestWorkspaceExitKubernetesBrowser$' -count=1 -v ./internal/server`。证据路径使用新文件。失败后读取该轮证据的 `failure.stage` 和独占数据库记录，再用新数据库和专用测试成员重跑。
5. 核对原连接撤销和可信 CRI/CSI 回执、浏览器保留期限和组织工单渠道、原卷读回摘要、普通成员 `403` 与数据库零记录、运营 `202` 及审计关联。领取前回读真实 Runner 状态和清理结果。比对领取文件和原卷的字节数及 SHA-256，核对领取审计的操作者和传输结果。

## 2026-12-11 实测

12:13:59–12:17:38（UTC+8），以提交 `08b593f4720712dad1e901a622d7f4a3cd2f99d2` 完成 11 项断言。使用 B 线独占 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、原生 DSH 0.2.2-rc.5 与 Chrome Headless Shell 155.0.8059.39。Bento 测试进程直连隔离沙盒 Pod。浏览器运行在 macOS，通过仅供本轮使用的转发接入真实 HTTPS 和签名测试 OIDC，数据库观察复用隔离 PostgreSQL 容器中的 `psql` 并使用独立只读角色。

前一轮遇到节点磁盘压力与 CSI 注册失效。调整独占节点的磁盘驱逐门槛并恢复 CSI 注册后，从新数据库复跑。最终轮的对照账号首次准备超时，手动在门户点击一次「重试准备」后进入原生 DSH。两个成员在提交退出前均已建立实际连接并完成 PDF 读回。

| 检查           | 实测结果                                                                                                                                                                                                                                   |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 正常退出与连接 | 运营提交退出返回 `202`，先回读 `pending_confirmation`。活动 WebSocket 在 57 ms 内关闭。旧会话、旧票据、旧环境与重新登录分别返回 `401`、`404`、`401`、`403`。                                                                               |
| 原写入权与保留 | 可信 `k3s-cri/hostpath-csi` 回执关联原关闭操作、实例和卷。门户显示旧写入权回收已确认、保留截止为 13:16:19（UTC+8）、受控取回渠道为组织工单。独立 Pod 只读挂载原卷，原 PDF 为 329 字节，摘要一致。                                          |
| 成员与运营权限 | 活跃普通成员用同一授权内容提交返回 `403`，只读数据库查询得到零条取回记录。授权运营提交返回 `202`，按 `Location` 回读原操作。数据库仅有一条授权记录，关联原 Workspace、原退出、关闭操作、原卷、运营操作者、测试工单及单文件路径。           |
| 实际提取与领取 | 受限 Runner 从原卷只读提取，操作显示 `extracted`，清理状态为 `confirmed`，Kubernetes 回读无取回 Job 或 Pod。运营在浏览器领取 329 字节，SHA-256 与原始文件和原卷读回一致。领取审计回读为 `server_write_completed`，外部交接显示「未确认」。 |
| 对照成员       | 退出和取回之后，原 Workspace、实例和 PVC/PV UID 保持一致，WebSocket 仍为 `101`，原 PDF 读回摘要一致。                                                                                                                                      |

- Workspace · `70c74243-68b9-47ba-ac20-328b3eb5c74e`
- 原 PVC/PV UID · `cd74cbfd-1f5f-46d4-a49d-c5d2f94f2fb1` / `945b5cb4-7f7e-4b93-949c-1964f6230ae9`
- 退出 / 关闭操作 · `92b93a03-0e10-49f1-82e7-aa0a83b50d42` / `9e856f4a-204a-4ff3-b549-12db42919272`
- 运营 / 测试工单 · `ben-a03-operator` / `BEN-09-03-ea573abd-4691-4897-b18a-dce2ee331208`
- 取回操作 / Job / 领取审计 · `53c00f06-0a6f-40bf-8c86-70cb394ae7c1` / `8e85aa78-215e-408c-8c74-71dc7dd9d030` / `9abbdde0-69cf-4502-8d11-7615a4220a01`
- PDF SHA-256 · `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`

BEN-09-03 开发状态为「已实现」。核准目标拓扑与组织对外交付仍受阻。

## 历史验收记录

2026-12-10，BEN-09-03 在上述隔离栈中通过浏览器退出。真实 Gateway 上的活动流断开，测试上游收到请求取消；原 Workspace 入口和原门户会话返回 `401`，该成员重新通过测试 OIDC 登录返回 `403`。页面显示已撤权与断连请求时间、待确认的写入权回收，随后显示退出完成、原 Workspace 保留、保留截止时间和组织工单渠道。替身 Provider 提供绑定和写入权释放结论，实际 close worker 使用原绑定推进持久状态。真实旧写入端和原卷文件由后续 [BEN-A03 联验](BEN-A03-EXIT-VERIFICATION.md)覆盖。[浏览器验收场景](../../../scripts/acceptance/operations-exit.mjs)

2026-12-11，BEN-09-03 在 B 线独占 HTTPS、PostgreSQL、K3s 和原生 DSH 中，同次通过正常退出、撤销旧会话与连接、可信 CRI/CSI 写入权回收、原卷摘要复核及运营授权受理。普通成员被拒且无取回记录，运营工单与原退出和取回操作同库关联。真实只读 Runner 完成提取和清理，隔离浏览器领取摘要一致。核准目标拓扑与组织对外交付仍受阻。
