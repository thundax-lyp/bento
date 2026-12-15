# BEN-09-05 重投与重新加入

变更基线为 `7482939`（#52）。从隔离 HTTPS 运营恢复入口和原门户 Workspace 接口验证 [BEN-09-05](../../10-requirements/BENTO-REQUIREMENTS.md#ben-09-成员准入与退出)，使用原退出和销毁操作核对结果。

## 版本与验证条件

下文指定运行的被测 Bento 源码提交为 `dc711b61973c`。其他轮次按各自记录。

## 验收步骤

| 场景                   | 核对结果                                                                                                                 |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| 退出回执重投           | 返回同一退出操作 ID。恢复后，重投原退出操作不撤销新会话。                                                                |
| 保留期内重新加入       | 显式恢复后可创建新登录会话。匹配原写入权回收且处于保留期时，只受理一次原卷重开。确认新 Pod UID、原 PVC/PV 绑定和原文件。 |
| 销毁待确认时重新加入   | 登录成功，默认 Workspace 打开返回 `409`。保持原销毁锁、原退出及销毁记录。                                                |
| 确认在线销毁后重新加入 | 首次打开以新的 Workspace ID 和分配键创建新卷。旧操作仍可查询。确认旧文件、DSH 会话历史、附件和配置路径在新卷均为空。     |

## 2026-12-11 server-007 核准 MVP 目标

使用 B 线独占 `bento-l3-ben0905` 环境，回环入口为 `127.0.0.1:18083`。Bento Server 从 `80ecf90898f825eac39c418e2e1df612d721037a` 构建，平台 K3s 运行两个 Server 副本，沙盒 K3s 运行 Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和固定原生 DSH 0.2.2-rc.5。平台与沙盒使用两个不同的 `kube-system` UID。Chromium Headless Shell 160.0.8195.19 信任本轮 CA，经 HTTPS 门户和真实 Keycloak 26.8.2 登录。使用 PostgreSQL 17.11 及独立只读审计身份。模型调用使用固定流式夹具。Workspace 使用 1 GiB RWOP、`Immediate`、`Delete`，保留期 1 小时。

保留轮于 17:45:52–17:49:00（北京时间）通过五组检查。

- 浏览器模拟已提交的退出请求丢失回执。被拦截的原回执、同键重投和原操作查询均指向退出操作 `426add42-c9b1-4d30-90d5-fe86300f5e0a`。旧会话返回 `401`，旧票据在有效期内返回 `404`，原 DSH WebSocket 关闭。
- 可信 CRI/CSI 回执确认旧写入权已回收，关停操作为 `097521ca-e980-4ce5-afad-24ef8c90e43a`。运营显式恢复同一身份后重新登录，旧退出操作在重开前后重投均保持新会话有效，第二张原票据在有效期内仍返回 `404`。同键打开重投均指向 `fdb9c7de-67fd-42c9-a7c9-5910dd36b12d`，PostgreSQL 仅有一条原退出和一条匹配的成功重开。
- Workspace `eb7359b6-ec3b-414a-a651-a82248b939d5` 与 PVC/PV UID `30d91218-7192-4f93-8213-21275f57a0c4` / `5e59e64d-f8c8-41c3-ac85-52f95c8db955` 保持。新 Pod UID 为 `3dfff877-a26e-4537-adf9-f1c1ed84d1ac`。对照成员保持原 Workspace、Pod、PVC/PV 和 `101` WebSocket。两个卷均读回 589 字节 PDF，SHA-256 为 `0f3532d1a35757210ffc8a996a664de736aece393ed2ca1d20860ba8ed1a17cf`。
- `retained-03.json` SHA-256 为 `2863d806e268ed2900ea8960053d2530c6dcde39d9ca6714e6b74321174ad909`。

基线销毁轮确认了待销毁锁和 CSI 回收，但在线删除后默认查询仍投影原锁，门户按钮无法发出首次打开请求。独立 PostgreSQL 上的 `TestAdmissionHTTP/WorkspaceDisposition` 用基线查询复现 `destruction_locked`。在 `788a0261973f00260ad761dfd6ae2d7a99cd927f` 的候选实现上，完整 `TestAdmissionHTTP` 通过，覆盖待确认时保留原锁、确认后查询可首次打开、GET 无分配副作用、旧 Workspace 访问被拒和原卷重开。

销毁轮以该候选提交在全新专用数据库上于 17:54:01–17:57:32（北京时间）通过六组检查。

- 原 Workspace `4445930f-ba40-4907-aa80-3962c66028e6`、PVC/PV UID `b68aab3e-a428-4379-a3e2-3ffcce1dfbcb` / `ef06d464-e221-4ab0-be32-9109af220a46` 的原生 DSH 写入了 PDF、会话历史、附件和主题配置标记。旧写入权回收后，待销毁重新准入与 Keycloak 登录成功，默认查询仍显示锁定，打开返回 `409`、获取原环境入口返回 `404`。原退出 `ce97d85b-6c0f-431a-a5af-02c5962c0b61`、销毁 `3e081e0b-13fe-46dc-b979-86cf58b999ca` 及原卷绑定保持。
- 只给执行器开放这一合成 claim 的删除权限。HostPath 观察器确认原 PVC、PV、CSI 目录消失和匹配的 DeleteVolume 成功，CSI 事件摘要为 `3fe77633e82f54c1a7328d8b9e8bac886fd6e5c7ebf8507c087af826c741aec3`。在线删除与 CSI 回收均为 `confirmed`，容量和备份仍待确认。
- 在线删除确认后，运营按原批准条件重投恢复并以同一 Keycloak 身份创建新会话，默认查询显示 `uninitialized`。从门户首次打开得到 Workspace `6a43c61e-e872-4caf-ae0e-98147df25d2c`、分配键 `c9a5c6c4-52aa-4f5b-a453-57c6dda73721`、PVC/PV UID `c1a711b4-2957-4f91-b98b-f8cc91d89fd1` / `49e6891a-e92c-4fd9-9349-707bbdf3fc80`。原退出与销毁各有一笔且仍可回读，新卷没有原 PDF、会话历史、附件和主题配置标记。对照成员保持原绑定、`101` WebSocket 与 PDF 摘要。
- `destroy-fixed.json` SHA-256 为 `7576fc96e899d78a3a8b1ed95a5095832f19e0ba4fdc5d7a7163d48a11a87317`。

候选提交的保留轮在 18:00:45–18:03:40（北京时间）于另一全新数据库通过五组检查。开卷使用 Workspace `2ec6388b-d7ea-4409-b372-8de15b4a5880` 和原 PVC/PV UID `d5748d24-cea7-48d2-bee4-36e251ec892b` / `fb0b589e-a837-4023-a40c-a9a0a681ab80`。PostgreSQL 只记录一笔原退出及一笔匹配的重开，旧票据仍被拒绝。DSH WebSocket 建立后曾收到一次文件读回 `502`，同一绑定上重试一次通过并验证摘要，未重投开卷。对照成员保持原绑定、WebSocket 和文件。前一轮同类 `502` 导致读回断言未完成，根因待定位。

- `retained-retry.json` SHA-256 为 `d356fa3bc009714577e2c1794cb5d17ba983dfaf778e16da7167ba1cfd6cb3e6`。
- 原始证据位于 server-007 的 `~/bento-dev/bento-l3/evidence/ben-09-05-mvp-80ecf90/`，包括候选两轮浏览器 JSON、基线失败记录、现场拓扑、CSI 回执和 PostgreSQL 回归日志。以 `sha256sum -c SHA256SUMS --quiet` 核对。

BEN-09-05 的四个功能场景在核准 MVP 环境通过。P03 的生产组织 OIDC、生产部署、运营批准与恢复策略仍待验。

## 核准 MVP 环境复跑

沿用 [BEN-09-03 的双集群正常入口部署](BEN-09-03-EXIT-RETRIEVAL-VERIFICATION.md#核准-mvp-环境的复跑入口)。使用本轮独占集群、入口、Keycloak realm 和 PostgreSQL。两个场景分别使用独立的目标成员、对照成员和运营账号。为目标与对照成员配置实际原生 DSH 和 RWOP Workspace。销毁场景使用支持 CSI 回收的 `Delete` StorageClass。

1. 复制[退出配置示例](../../../scripts/acceptance/ben-a03-exit.example.json)。配置 Keycloak 表单账户、HTTPS 门户、Kubernetes 绑定观察、原 CRI/CSI 写入权回执和合成 PDF。将 Gateway 票据有效期设为 5 分钟，以便在到期前验证旧票据。
2. 在 `operationsExit.rejoin` 中设置 `identityFile`、`observeCommand`。前者只含目标成员的 `issuer` 和 `subject`。后者以 Node 运行[现场观察器](../../../scripts/acceptance/ben-09-05-kubernetes.mjs)，传入独占沙盒容器名、其 `kube-system` UID、只读审计 DSN 的环境变量名及可销毁的合成成员。用仅有 SELECT 权限的 PostgreSQL 账号读取 `default_workspace`、`workspace_member_exit`、`workspace_close_operation`、`workspace_reopen_operation` 和 `workspace_destruction_operation`。
3. 保留轮不配置 `authorizeDeleteCommand`。销毁轮启用独立删除 ServiceAccount 及 HostPath 在线删除和 CSI 回收观察器。先保持删除 ServiceAccount 无 PVC 删除权限。将 `authorizeDeleteCommand` 指向同一观察器的 `authorize` 子命令。重登和拒绝断言通过后，由该命令按合成成员、原操作、原 PVC/PV UID 核对目标，只授权删除对应 claim。自动化对照成员与销毁目标必须使用不同绑定。
4. 分别运行下列命令，给每轮指定新证据路径。核对输出的退出、关停、重开、销毁及新分配记录。确认销毁轮的旧文件及 DSH 历史、附件和配置标记在销毁前存在，且可从对照卷读回原 PDF。

```sh
node scripts/acceptance/ben-a01.mjs --operations-exit "$BENTO_BEN0905_BROWSER_CONFIG" "$BENTO_BEN0905_EVIDENCE"
```

## 数据库升级

同一 PostgreSQL 的 Server 副本需要协调切换。新版保留原退出的生效时间和 Workspace 绑定，并用部分唯一索引保证每名成员只有一个当前默认 Workspace。连接该库的旧版 Server 依赖迁移前的成员唯一约束，应在新版启动迁移前停止旧版写入。

## 实验步骤与复跑入口

- 将 `BENTO_AUTH_TEST_DATABASE_URL` 和 `BENTO_WORKSPACE_TEST_DATABASE_URL` 指向本次实验专属 PostgreSQL 数据库，执行 `go -C apps/bento-server test -race ./...`。HTTPS 回归使用签名测试 OIDC 和 Provider 替身。
- 在本次实验专属 K3s 上部署 Agent Sandbox、CSI HostPath 和 `bento-destroy-rwop` StorageClass。准备独立 PostgreSQL、测试运行时镜像、退出证据命名空间、写入端回收观察器和仅能删除指定 PVC 的凭据。使用 `BENTO_DESTRUCTION_TEST_KUBECONFIG`、`BENTO_DESTRUCTION_TEST_DELETER_KUBECONFIG`、`BENTO_DESTRUCTION_TEST_NAMESPACE`、`BENTO_STOP_TEST_NODE` 和 `BENTO_REJOIN_TEST_IMAGE` 配置 [真实 Provider HTTPS 测试](../../../apps/bento-server/internal/workspace/destruction_kubernetes_test.go)，运行 `go -C apps/bento-server test -count=1 -v -run '^TestDestructionWorkerKubernetesHTTP$' ./internal/workspace`。
- 真实 Provider 测试使用数据库会话和临时运行时镜像。实际登录回调及旧票据由 [签名 OIDC HTTPS 测试](../../../apps/bento-server/internal/server/admission_test.go)核对。P03 通过须有核准部署的完整实测记录。

## 2026-12-10 验收记录

- 隔离 PostgreSQL 17.12 上，`go -C apps/bento-server test -race ./...` 和 `npm run check` 通过。从 PR 基线数据库结构启动新版时，原退出 ID、成员 ID、Workspace ID 和撤销生效时间均保持。
- 提交 `dc711b6` 的真实 Provider 联验在 141.92 秒通过。环境为 隔离 K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和 PostgreSQL 17.11。CSI 在独立容器中注册，测试卷实际以 RWOP 挂载。旧 Pod 获得可信关闭证据后，原卷在新 Pod 中读回文件。处置待确认时恢复登录资格仍无法打开原 Workspace。在线文件删除和 CSI 回收分别确认后，首次分配获得新 PVC/PV，原文件及三个 DSH 数据路径均为空，原操作可回读，控制成员文件保持。
- K3s 运行使用预置测试会话和临时运行时镜像。签名 OIDC 与 Gateway 旧票据另由生产 Server HTTPS 回归验证。Readiness 记录为「已实现 / 受阻」，P03 核准部署上的完整链路仍待取证。

## 历史验收记录

2026-12-10，BEN-09-05 增加运营显式恢复入口。隔离 PostgreSQL 和签名测试 OIDC 的 HTTPS 回归覆盖原退出操作重投、身份错配和越权拦截、保留期和写入权限制、销毁锁、空 Workspace 首次分配，以及恢复后的旧会话和票据失效。本线隔离 K3s 联验读回原 PVC/PV 的文件，并确认在线销毁后的空卷及原处置审计。P03 核准部署完整链路待验。

## 2026-12-15 C 线隔离回归

BEN-09-05 的退出重投、保留期重开、销毁锁定与首次分配状态回归通过。P03 仍受阻。C 线常驻测试底座已更新，仍缺生产组织 OIDC、部署与运营恢复策略核准依据。

Bento `87036c69840be5b92a782b84a69cb2b4bf7ab8de`，Go 1.25.3，独占 PostgreSQL 17.12，UTC，私有 Unix socket。Go 测试进程使用 HTTPS 测试服务、合成身份提供方和环境替身。本地回归与下述部署分开执行。首轮 Server 测试通过，Workspace 测试为键值连接串追加 schema 参数后无法连接。改用新库，将 `BENTO_AUTH_TEST_DATABASE_URL` 与 `BENTO_WORKSPACE_TEST_DATABASE_URL` 均设为该库的 PostgreSQL URL 后重跑。

```sh
go -C apps/bento-server test -p 1 -race -count=1 -v ./internal/server ./internal/workspace -run '^(TestAdmissionHTTP|TestExit.*|TestReopenReservesAndPublishesOriginalVolume|TestDestructionRequestHTTP)$'
```

- [退出测试](../../../apps/bento-server/internal/workspace/exit_test.go)同键重投返回 202，Location 保持原操作。未注入真实网络丢包。
- [准入测试](../../../apps/bento-server/internal/server/admission_test.go)中，恢复后旧会话返回 401。写入权未确认及预置过期一秒时打开均返回 409。预置匹配释放及剩余一小时后，两次打开均返回 202，响应一致，重开记录关联原关停操作。
- 销毁待确认时重新登录仍显示 `destruction_locked`，打开返回 409，未新增分配。模拟确认后查询显示 `uninitialized`，查询未分配，旧入口返回 404，首次打开返回 202。

两包均通过，无跳过。未实测组织审批、实际保留窗口、真实写入权回收、原卷文件摘要及新卷空目录。正式复跑沿用上文双集群步骤，并按 BEN-P03 核准保留和备份范围，演练恢复后核对归属、文件完整性及销毁记录。C 线受控运行 `bento-c-ben0905-87036c6` 中的 `attempt1.log`、`run.log` 分别记录首轮与复测，独占库已停止。

### C 线常驻底座校准

从同一提交用 `git archive --format=tar.gz HEAD` 解包，在归档根目录运行 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go -C apps/bento-server build -o ../../bento-server .`。经 C 线 Worker 运维入口在常驻底座独立升级目录校验源码和二进制，沿用底座 Dockerfile.server 构建并导入平台 K3s，滚动更新 bento-server。原版本为 `999ebad`。

双副本就绪，镜像 ID 均为 `sha256:d260c94dfc1b3001229d6e213fe18e12ef3dfd3fedfb50b8b94da322c373c285`。两个进程的 SHA-256 均与本机构建的 `783c61ec8e4901761054a4b8457a2339f77b8e73f1f997a232671ecae2ff64f9` 一致。两个副本和 HTTPS 门户均返回 303，数据库接受连接，沙盒节点 Ready，PVC/PV 绑定未变。首次误查 bento realm 返回 404，按底座配置复查 bento-l4base discovery 返回 200。原始记录见上述受控运行的 `source.sha`、`rollout.log`、`health.log`。

常驻底座禁止移除成员和销毁工作区。以下操作仅在独占临时环境执行。

### 独占双集群业务预验证

2026-12-15，受控运行 `bento-c-ben0905-87036c6`。平台和沙盒分别为单节点 K3s v1.34.1+k3s1，独立网络和卷，两个 Server 副本。PostgreSQL 17.11、Keycloak 26.8.2 新建合成身份、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、1 GiB RWOP、Immediate、Delete、保留期一小时，票据五分钟。原生 DSH 0.2.2-rc.5 从同版归档构建，镜像 ID `sha256:0e0a4ed8cb2ba22b44339c9182e88c282bfe73a0928a8026e1c54a6d172deb0c`。平台和沙盒 CPU 上限由各 3 核调整为 8 和 4 核，第二版复验前沙盒内存上限由 3 调至 5 GiB。见 `resources.log`。不据此判定生产性能。

沿用上文核准 MVP 复跑步骤。以两名不同目标、一个对照和一个运营账号通过 Chromium 160.0.8195.19 登录。两轮共用对照卷，各写唯一文件名，PDF 为 374 字节，SHA-256 为 `177b7eea1330050a0dc47e54433ff2117a1635e15a4facc8dc313af8e88716c2`。运行目录下执行 `NODE_EXTRA_CA_CERTS="$PWD/ca.crt" node launch.mjs retain "$OUT"` 和对应的 `destroy` 轮。入口调用仓库 `ben-a01.mjs --operations-exit` 的临时副本，适配回环代理、证书公钥固定、门户重试和独占集群观察。单步观察 180 秒。使用只读审计角色，观察器固定本轮集群 UID 和销毁目标，仅在核对原操作、锁、卷和受阻访问后向执行器授权单个 claim。原始材料限 C 线授权人员复核。

**第一版** `87036c69840be5b92a782b84a69cb2b4bf7ab8de`。与常驻升级使用同一 Server 镜像及进程摘要。初始 Workspace 和 PVC 均为空，删除执行器无通用删除授权。滚动时旧 Pod 消失造成一次读取失败，按稳定副本重查成功。见 `ready.log`、`dsh-ready.log`、`steady.log`。

- `retain1.json` 首次打开等待入口超时。重新登录，`retain2.json` 证实丢弃已提交响应后同键重投和查询均为 `9e235125-436e-4d7d-983c-b27f21b697b7`，旧会话 401、旧票据 404、连接关闭。可信释放后重新准入，原卷重开成功，但浏览器等待 DSH WebSocket 超时。同期观测到静态资源 401 和 PDF 导入 502，原因未确认。该轮不计整轮通过。
- `retained-audit.log` 记录唯一匹配重开 `d8e91059-a7dd-4a41-be98-875f0efabf88` 和原卷绑定。另行从门户登录，`readback.jsonl` 记录目标、对照均建立 101，按原路径读回相同摘要。
- `destroy1.json` 六组通过。门户出现“重试准备”后重试原操作。原退出 `82131d3f-5838-4264-aa3e-4c2d439ecfb4`、销毁 `e253f1eb-0255-483e-933b-db871e862d93` 均保留，待确认时重新登录仍锁定，打开 409、旧入口 404。在线删除、CSI 和 HostPath 分配释放确认后首次打开，原 Workspace `b83071c6-de4b-46dd-a6d3-6a7701b140b0` 变为 `997d1ae4-1118-4c01-b248-0e4fd752d3be`，分配键、Pod 和卷均更换，旧 PDF、会话、附件与主题标记均不存在，对照连接和文件不变。见 `deletion-proof.log`、`archive.log`。备份仍待确认。

**第二版** `1f13de72cac9b7022b803347e9dc98b42667a64d`。#176 修改了退出时的共享关停查询，并在无访问路由时等待迟到写入端的启动探针。已使用的原卷仍须有可信释放回执，因此两轮均换空库、换卷重跑。DSH 构建目录与验收脚本在两提交间无变更，沿用第一版 DSH。常驻及独立双副本均为 Server 镜像 ID `sha256:8f561578fc91233269963bfc90c7309837a822fa6745cb185036bf4cad14d78b`，进程 SHA-256 `b50e0fba536c8cb2df3d0ac11300154dc7032ca3c47112b48f145772dde84ccd`。滚动时一次查询命中已结束的旧 Pod，稳定后两个新进程均重新核对。见 `latest/rollout.log`、`latest/isolated.log` 和 `latest/steady.log`。

- `latest/retain.json` 六组通过。原退出 `e5306b2e-889f-4fea-8e0a-f3ca18009ded`。先恢复登录，释放前打开返回 409，释放后仅一笔重开 `13bdc36d-e606-42f0-ae87-c1e2ef21da18`。原卷首次读取 502，按脚本一秒后在同一绑定读回原摘要。保留该间歇错误，原因未确认。
- `latest/destroy.json` 六组通过。原退出 `593c3877-f575-48ed-954c-a39fc88e59e7`、原销毁 `a029fb3e-8aa0-4b9c-9f88-aacfabf8ad11` 的锁定与销毁后新分配均经门户复验。回执与卷见 `latest/archive.log`。
- 额外回归见 `latest/run.log`。在上文测试命令中增加 `./internal/environment` 及 `Test.*StopBinding.*`，包括 `TestExitMountWait`。该轮浏览器使用已挂载卷，迟到挂载业务证据见 [BEN-09-04](BEN-09-04-EXIT-VERIFICATION.md)。

### 2026-12-15 模拟组织审批与恢复

用户指定模拟生产组织 OIDC、目标部署和运营恢复策略，MASTER 指定独立 Keycloak、固定 issuer/sub、独立运营账号、关联工单和双副本条件。按该范围核验 BEN-09-05 的四项功能。组织审批由测试驱动按策略模拟，登录、运营请求、退出撤权、原生 DSH 文件、关停回执及销毁均在独立环境实际执行。

本轮采用第二版源码、镜像、依赖和超时，另建空数据库和新卷，沙盒内存上限调至 6 GiB。见 `sim/ready.log`。按 `sim/policy.md`，恢复登录和恢复数据分开批准。仅在未进入销毁、核对原写入权且仍在保留期内时恢复原卷。销毁已受理时拒绝原卷，已销毁时只准新分配。备份单独保留，恢复不得使旧卷复活。

在受控运行目录按前述步骤配置全新测试身份和绑定，依次设置 `mode=retain`、`mode=destroy` 执行下列命令。使用新运行号及输出目录避免覆盖原件。应用侧记录真实运营账号及带工单号的原因。模拟台账按主体摘要、工单、原退出及原卷绑定核对申请、审核、拒绝、批准和恢复。不同主体及普通成员的请求也从同一恢复入口提交。

```sh
C905_RUN=01 NODE_EXTRA_CA_CERTS="$PWD/ca.crt" node launch-sim.mjs "$mode" "sim/$mode.json"
```

- **回执丢失。** 工单 `SIM-905-retain-01` 的首次退出响应在浏览器端丢弃，同键重投和原操作查询均指向 `6f0668cb-dd32-4c62-9df7-d668a7ed7252`。旧会话 401、有效期内旧票据 404、原 WebSocket 关闭。恢复后重投不撤销新会话，第二张旧票据仍为 404。
- **保留期重开。** 普通成员代批 403，运营提交不同主体 409。北京时间 11:53:01 批准匹配身份恢复登录，写入权尚未确认，打开 409。11:53:08 确认原写入权释放，11:53:09 受理重开。两次同键打开只记录一笔匹配的成功重开 `cb81dba8-cf27-485f-84e2-5d31b5f882c1`。Workspace `63ae27b6-774d-4d9f-8a3d-f5bfbdc14e1e` 和 PVC/PV `03f2fe9e-bfd7-4835-ac50-926c29e87fae` / `a4814543-25c1-4c4e-ad90-0e35e9240c15` 保持，Pod UID 改变。原路径 `/workspace/bento-a03-d4c0ea5a-7bf7-4c91-bb77-800fac1f547c.pdf` 一次读回上述 374 字节摘要。见 `sim/retain.json`。
- **销毁待确认。** 工单 `SIM-905-destroy-01` 的原退出为 `5a673c06-cbc1-4e2a-bf82-462e0d502a7b`。成员提交申请 `5bc9f41d-0743-4369-b615-587f04ccbd91`，运营确认 `86083d3a-d224-40b8-89fd-ab875321c7ef`。数据库记录 11:55:25.507 受理销毁 `98303939-0c71-4b00-a5aa-4568da5dfd7a`，11:55:25.977 恢复登录，11:55:38.021 确认在线删除。中间窗口以同一身份重登，仍为 `destruction_locked`，打开 409、原入口 404，原退出、销毁操作和卷绑定不变。
- **销毁后新分配。** 原 Workspace `2e55b2ba-1f2e-4b38-b0e4-908221a2b34c` 的在线删除、CSI 回收和 HostPath 分配释放均确认。用同一身份重登，查询为未分配，原入口仍为 404。首次打开得到 `36f4c507-f9b6-4006-8e82-3c4c84731912`，分配键、Pod、PVC、PV 全部改变。销毁前已核实的 PDF、会话历史、附件与主题配置标记均未带入。原退出和销毁各一笔，均可回读。见 `sim/destroy.json`。

两轮各六组断言通过，对照成员均保持原连接 101、原卷和文件摘要。保留轮对照成员首次准备时通过门户重试两次，沿用原操作；重开文件读回无重试。两轮工单分别见 `sim/SIM-905-retain-01.jsonl` 和 `sim/SIM-905-destroy-01.jsonl`。用 `sim/audit.sh` 导出只读记录 `sim/postgres.jsonl`，运行 `node sim/verify.mjs` 核对工单、角色、时序与操作 ID，结果见 `sim/verify.log`。卷及可信回执在 `sim/archive.log`。两份浏览器结果 SHA-256 依次为 `2eabc4440275949048d5d78a42ad7ff444c254fc88a147ad5a614d6e95d42df5` 和 `97ec5d5d9cff24e8b62e3691b4f2e65a595a017380511d84f30ebf0f7888fbcb`。

**BEN-09-05 在指定模拟条件下功能验收通过。** 11:56 清理独立授权、测试容器、卷、网络、临时镜像标签和测试凭据，常驻双副本健康、原卷绑定未变，见 `cleanup.log`。真实组织审批、生产 OIDC、生产拓扑和恢复策略未实测。模拟组织使用单机双集群和合成身份，备份状态为 `pending_confirmation`，生产差异见 [BEN-P03](../CURRENT-READINESS.md#ben-p03-退出验收)。
