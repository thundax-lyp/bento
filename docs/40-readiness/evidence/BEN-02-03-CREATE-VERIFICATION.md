# BEN-02-03 后端创建结果未知

验收阶段为 BEN-A04，变更基线为 `ee5a47a`（#57）。故障注入位于 Bento Provider 与隔离 Kubernetes API 之间。门户收到正常的 `202` 并按 `Location` 查询原操作。

## 版本与验证条件

保存记录的 [PR #60](https://github.com/thundax-lyp/bento/pull/60) 最终候选为 [`b0f16cefd29d`](https://github.com/thundax-lyp/bento/commit/b0f16cefd29d1dd08ebeb307b946c492621ec738)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 隔离复跑

1. 按[测试前置校验](../../../apps/bento-server/internal/workspace/open_create_fault_test.go)配置节点名，在独占节点准备 K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1，并核对 CSI 已注册。创建 `bento-open-rwop` StorageClass，使用 `hostpath.csi.k8s.io`、`Immediate` 绑定和 `Delete` 回收。嵌套 K3s 的挂载传播受限时，在独占节点的挂载命名空间运行 CSI 插件，保留 attacher、provisioner、node-driver-registrar。
2. 用 [验收应用](../../../scripts/acceptance/fixtures/ben-02-03/main.go)构建适合节点架构的静态 `fixture`，与 [Dockerfile](../../../scripts/acceptance/fixtures/ben-02-03/Dockerfile)一同放在临时构建目录，构建并导入名称以 `bento-l2-ben0203-` 开头的镜像。
3. 通过受保护的本次实验配置提供 `BENTO_CREATE_TEST_KUBECONFIG`（`default` context）、`BENTO_CREATE_TEST_IMAGE` 和独立 `BENTO_WORKSPACE_TEST_DATABASE_URL`（`timezone=UTC`）。运行 `go -C apps/bento-server test -v -count=1 -run '^TestDefaultOpenKubernetesCreateUnknown$' ./internal/workspace`。测试创建临时命名空间、数据库 schema、HTTPS 故障代理和仅回环可达的 Pod 端口转发。
4. 运行 `node --test scripts/acceptance/ben-02-02-portal.test.mjs`，核对原平台回执丢失行为、刷新续查及后端长期待确认后继续查询。测试结束后核对临时命名空间、schema、测试容器、镜像与网络已清理。

## 证据

| 故障与恢复               | 断言                                                                                                                                                                                                                                        |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| PVC 请求未到达           | 转发前断开创建请求。独立查询确认零 PVC、零 Sandbox，Bento 为原操作返回 `pending_confirmation`，拒绝签发环境入口。恢复读权限并获得明确不存在的读回后，使用原预留身份创建。                                                                   |
| Sandbox 已创建且回执丢失 | 代理收到真实 `201`，记录 Sandbox UID 后断开。读取故障期间保持原操作和未绑定的数据库记录，PVC 提交总数为两次（一次未转发、一次成功）、Sandbox 提交为一次。                                                                                   |
| 持续未知和绑定不符       | 原打开操作可从 Workspace 摘要续查，无应用地址。解除读故障后篡改原 Sandbox 的卷标签，再次查询仍待确认，无新建请求且无 Gateway 入口。                                                                                                         |
| 恢复原资源               | 恢复原标签后原操作成功。同键重投返回原操作。逐项核对 Workspace、幂等键、PVC/PV UID、Sandbox UID、Pod UID 与卷归属，原 PVC 具有成功供应事件，实际 RWOP 挂载可写可读。Gateway 签发并兑换原环境的一次性入口，成功读取运行在原 Pod 的验收应用。 |

2026-12-10 正式联验在 36.79 秒内通过。原操作为 `90e7fad0-b3df-4ac2-a174-e057148ce7b5`。PVC UID 为 `961f4715-ac0c-4d65-b661-d552e5030584`，PV UID 为 `f0825f37-a7c9-4076-a230-4c5a87289d24`，Sandbox UID 为 `3ee379c2-116a-4a9e-bc73-8a1d6e9e2a9d`，Pod UID 为 `7fb54a07-9069-4d3b-b1a8-540857b830e4`。同日，门户脚本 3 项回归、`npm run check` 和带隔离 PostgreSQL 的 `go -C apps/bento-server test -race -count=1 ./...` 均通过。

隔离栈使用 PostgreSQL、预置测试成员的真实 Bento 会话、真实 HTTPS 门户路由和 Gateway，以及 Kubernetes 内的验收应用。门户脚本另用 Node 测试续查和跳转。核准目标部署的身份入口、生产模板、浏览器和原生 DSH 联验仍待完成，Readiness 记为「已实现 / 受阻」。

## 历史验收记录

BEN-02-03 在隔离 K3s 验证了创建请求未到达、资源已创建且回执丢失，以及持续无法观测。原操作持续可查询，绑定读回后使用同一个 PVC、Sandbox 和写入端进入环境。核准目标部署待验收。
