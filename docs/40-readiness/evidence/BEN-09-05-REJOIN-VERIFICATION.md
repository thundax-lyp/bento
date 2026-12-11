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
