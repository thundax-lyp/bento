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
