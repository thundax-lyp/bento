# BEN-02-02 并发打开与平台回执丢失

验收阶段为 BEN-A04，变更基线为 `0bb3de7`（#54）。使用隔离数据库、K3s 节点、测试命名空间和丢弃回执的 HTTPS 代理。

## 版本与验证条件

下文指定运行的被测 Bento 源码提交为 [`d514984eb75e`](https://github.com/thundax-lyp/bento/commit/d514984eb75e68a0e9fa75dac4160b8f2fb7444b)。其他轮次按各自记录。

## 实验步骤与复跑入口

1. 在专属 PostgreSQL 上配置 `BENTO_WORKSPACE_TEST_DATABASE_URL`。运行 `go -C apps/bento-server test -race -count=12 -run '^TestConcurrentDefaultOpenHTTP$' ./internal/workspace`。测试创建并清理随机数据库 schema。
2. 按[测试前置校验](../../../apps/bento-server/internal/workspace/open_kubernetes_test.go)配置专用节点名，将节点名传入 `TEST_NODE`，在该独占节点上准备 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1。创建 StorageClass `bento-open-rwop`，使用 `hostpath.csi.k8s.io`、`Immediate` 绑定及 `Delete` 回收。先确认 CSI sidecar 就绪，且 `kubectl get csinode "$TEST_NODE" -o jsonpath='{.spec.drivers[*].name}'` 包含该 driver。确认测试 PVC 以 `ReadWriteOncePod` 绑定并实际挂载到测试容器的 `/workspace`。
3. 如果嵌套 K3s 的 CSI Pod 因 Bidirectional 挂载传播无法启动，可将同版本 HostPath 插件进程直接放在**独占节点容器**的挂载命名空间运行。插件监听 `unix:///var/lib/kubelet/plugins/csi-hostpath/csi.sock`，节点 ID 与隔离节点配置一致。在该节点的 CSI StatefulSet 中保留 attacher、provisioner、node-driver-registrar，去掉原插件及其健康探测容器。重新确认注册及挂载后再执行正式联验。
4. 通过 `BENTO_OPEN_TEST_KUBECONFIG` 提供核实过的 kubeconfig，context 为 `default`。使用预先加载的 `BENTO_OPEN_TEST_IMAGE`，镜像名以 `bento-l2-ben0202-` 开头。测试镜像需包含 `sh`、`awk`、`cat`，监听 TCP 3080，启动时写入非空测试值到 `/run/bento/launch-token`。实际复跑用 K3s 基础镜像加上提供这两个启动行为的静态测试程序。
5. 执行 `go -C apps/bento-server test -v -count=1 -run '^TestConcurrentDefaultOpenKubernetesHTTP$' ./internal/workspace`。测试创建并删除随机命名空间。也可以在仓库中编译 Linux 测试二进制，在隔离节点外运行，通过该节点的 `kubectl` 执行 Provider 命令。
6. 运行 `node --test scripts/acceptance/ben-02-02-portal.test.mjs`。使用仓库门户脚本检查同页重投继续使用原键，以及刷新后按摘要中的操作 ID 查询并进入原 Workspace。

## 核对项与结果

| 核对项           | 隔离环境结果                                                                                                                                                                                                                                |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 同成员首次并发   | 两个 HTTPS 副本分别接收不同会话和幂等键。两者返回同一个操作 ID 和 `Location`，数据库只留一条当前 Workspace 记录。                                                                                                                           |
| 平台回执丢失     | 独占代理完整收到一个已持久化的 `202` 后断开该客户端响应。原键跨副本重投返回同一在途操作，摘要可用于续查。原操作最终返回 `succeeded`。                                                                                                       |
| 独立成员         | 控制成员使用相同键可正常分配独立资产，查询原成员操作返回 `404`。                                                                                                                                                                            |
| 数据库与后端对账 | 两条 Workspace 记录、三条打开键记录、零归档和零重开操作。真实集群合计两个 PVC、两个 PV、两个 Sandbox、两个 Pod。逐成员核对 PVC/PV、Sandbox、Pod UID 与数据库绑定，核对每个卷仅一个读写挂载 Pod。就绪后再次重投，四类 UID 和原卷写入值保持。 |

2026-12-10 基于实现提交 `d514984` 的正式 Provider 联验在 50.23 秒内通过，两次后端快照均符合上述断言。隔离环境使用 PostgreSQL 17.11、数据库会话及临时运行时镜像。门户脚本两项回归和带数据库的并发 HTTPS 回归通过。全量带数据库的 `go -C apps/bento-server test -race -count=1 ./...` 在两个测试 DSN 显式设置 `timezone=UTC` 后通过。Asia/Shanghai 会话下，既有 `TestAdmissionHTTP/WorkspaceDisposition` 对 `lastObservedAt` 的 UTC 字符串断言失败，在 #54 的基线入口重跑三次可复现。

Readiness 记为「已实现 / 受阻」。核准目标部署的真实身份入口、门户客户端和生产模板仍需完整联验。后端创建回执未知由 BEN-02-03 跟踪。

## 历史验收记录

BEN-02-02 已在隔离 HTTPS 双副本、PostgreSQL 和真实 Kubernetes Provider 上验证。并发打开与跨副本重投复用原操作和绑定，控制成员持有独立资产。A04 核准目标部署待完整验收。
