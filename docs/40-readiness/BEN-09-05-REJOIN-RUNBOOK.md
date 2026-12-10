# BEN-09-05 重投与重新加入

从独立 checkout `/Volumes/storage/workspace/bento-a` 的 #52 合并点 `7482939` 开始。使用 Bento A 专属 `bento-l2-ben0905` 资源验证 [BEN-09-05](../10-requirements/BENTO-REQUIREMENTS.md#ben-09-成员准入与退出)。使用运营 HTTPS 恢复入口和原门户 Workspace 接口。按原退出操作及工作区销毁操作查询审计。

## 验收步骤

| 场景                   | 核对结果                                                                                                                 |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| 退出回执重投           | 返回同一退出操作 ID。恢复后，重投原退出操作不撤销新会话。                                                                |
| 保留期内重新加入       | 显式恢复后可创建新登录会话。匹配原写入权回收且处于保留期时，只受理一次原卷重开。确认新 Pod UID、原 PVC/PV 绑定和原文件。 |
| 销毁待确认时重新加入   | 登录成功，默认 Workspace 打开返回 `409`。保持原销毁锁、原退出及销毁记录。                                                |
| 确认在线销毁后重新加入 | 首次打开以新的 Workspace ID 和分配键创建新卷。旧操作仍可查询。确认旧文件、DSH 会话历史、附件和配置路径在新卷均为空。     |

## 数据库升级

同一 PostgreSQL 的 Server 副本需要协调切换。新版保留原退出的生效时间和 Workspace 绑定，并用部分唯一索引保证每名成员只有一个当前默认 Workspace。连接该库的旧版 Server 依赖迁移前的成员唯一约束，应在新版启动迁移前停止旧版写入。

## 复跑

- 将 `BENTO_AUTH_TEST_DATABASE_URL` 和 `BENTO_WORKSPACE_TEST_DATABASE_URL` 指向本线专属 PostgreSQL 数据库，执行 `go -C apps/bento-server test -race ./...`。HTTPS 回归使用签名测试 OIDC 和 Provider 替身。
- 在本线专属 K3s 上部署 Agent Sandbox、CSI HostPath 和 `bento-destroy-rwop` StorageClass。准备独立 PostgreSQL、测试运行时镜像、退出证据命名空间、写入端回收观察器和仅能删除指定 PVC 的凭据。使用 `BENTO_DESTRUCTION_TEST_KUBECONFIG`、`BENTO_DESTRUCTION_TEST_DELETER_KUBECONFIG`、`BENTO_DESTRUCTION_TEST_NAMESPACE`、`BENTO_STOP_TEST_NODE` 和 `BENTO_REJOIN_TEST_IMAGE` 配置 [真实 Provider HTTPS 测试](../../apps/bento-server/internal/workspace/destruction_kubernetes_test.go)，运行 `go -C apps/bento-server test -count=1 -v -run '^TestDestructionWorkerKubernetesHTTP$' ./internal/workspace`。
- 真实 Provider 测试使用数据库会话和临时运行时镜像。实际登录回调及旧票据由 [签名 OIDC HTTPS 测试](../../apps/bento-server/admission_test.go)核对。P03 通过须有核准部署的完整实测记录。

## 2026-12-10 验收记录

- 隔离 PostgreSQL 17.12 上，`go -C apps/bento-server test -race ./...` 和 `npm run check` 通过。从 PR 基线数据库结构启动新版时，原退出 ID、成员 ID、Workspace ID 和撤销生效时间均保持。
- 提交 `dc711b6` 的真实 Provider 联验在 141.92 秒通过。环境为 Bento A 隔离 K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和 PostgreSQL 17.11。CSI 在独立容器中注册，测试卷实际以 RWOP 挂载。旧 Pod 获得可信关闭证据后，原卷在新 Pod 中读回文件。处置待确认时恢复登录资格仍无法打开原 Workspace。在线文件删除和 CSI 回收分别确认后，首次分配获得新 PVC/PV，原文件及三个 DSH 数据路径均为空，原操作可回读，控制成员文件保持。
- K3s 运行使用预置测试会话和临时运行时镜像。签名 OIDC 与 Gateway 旧票据另由生产 Server HTTPS 回归验证。Readiness 记录为「已实现 / 部分验收」，P03 核准部署上的完整链路仍待取证。
