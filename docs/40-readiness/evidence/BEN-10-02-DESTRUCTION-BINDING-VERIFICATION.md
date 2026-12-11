# BEN-10-02 销毁授权与原卷绑定联验

## 隔离复跑

1. 使用本轮专用 Docker K3s 节点，容器名、主机名和 Kubernetes 节点名均为 `bento-l3-ben1002`。安装 Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1，配置匹配的 attacher 与 provisioner RBAC。按 [容器化 K3s 的 CSI 挂载](BEN-A03-EXIT-VERIFICATION.md#容器化-k3s-的-csi-挂载) 建立共享挂载。CSI Pod 在 `default` 命名空间，用 `hostpath` 容器提供实际存储。创建 `bento-l3-ben1002` StorageClass，使用 `hostpath.csi.k8s.io`、`Immediate` 与 `Delete`。确认 CSINode 已登记驱动。隔离运行保留 hostpath、node-driver-registrar、attacher 和 provisioner。裁掉 liveness sidecar 时同步移除依赖它的 hostpath 探针。
2. 构建 [验收负载](../../../scripts/acceptance/fixtures/ben-a02-provider/Dockerfile) 并导入节点 containerd，标签为 `bento-l3-ben1002-fixture:1`。按节点架构构建 [关闭观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go) 放入节点容器的 `/tmp/ben1002-fence`。开启 kube-apiserver 审计，文件为节点内的 `/tmp/ben1002-audit.jsonl`。记录 PVC `delete` 和 `deletecollection` 的 `ResponseComplete`，审计级别为 `Request`。
3. 将 `BENTO_BEN1002_KUBECONFIG` 指向隔离节点的 `default` context，将 `BENTO_BEN1002_DATABASE_URL` 指向本轮 PostgreSQL。执行 `go -C apps/bento-server test ./internal/server -run '^TestDestructionBindingKubernetesHTTPS$' -count=1 -v`。入口从签名测试 OIDC 登录并在实际 HTTPS 门户调用 API。测试为两个成员开真实 RWOP 卷，使用节点观察器核对 CRI 停止和 CSI 卸载，并从 API 和数据库回读原操作。
4. 联验在两个独立命名空间执行。第一个场景在运营确认之后、受理之前替换 PVC。第二个场景使用真实受理取得持久锁，等工作器提交原目标后才替换 PVC。两处都由测试管理员先将原 PV 改为 `Retain`，再卸除旧 PVC 引用并创建同名 PVC。分配的替换 PVC 与 PV 均有新 UID。工作器专用 ServiceAccount 仅可删除当前测试目标名称下的 PVC。审计中每个场景应只有测试管理员发出的那一次 DELETE。
5. 重跑会新建独立命名空间。保留已核实的运行输出，再删除本轮节点和数据库容器及其临时资源。

## 隔离联验结果

2026-12-11，B 线独立服务器栈使用 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、签名测试 OIDC 和 Bento HTTPS 门户。两个成员经门户开卷后写入不同标记。运营退出由持久工作器推进，节点回执关联原 Pod 和 CSI 卸载。测试用 PostgreSQL 时钟把一笔确认置为已过期，其余申请、确认、授权和操作均通过正常 HTTPS 入口取得。

| 检查                  | 结果                                                                                                                                                                                     |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 普通成员和过期确认    | 普通成员确认和直接销毁返回 `403`。邻居不能读取原申请，也不能借用原申请取得其 Workspace 的销毁确认。运营提交已过期确认返回 `409`。这些请求均未留下持久销毁锁。                            |
| 确认后、受理前替换    | 实际 PVC、PV 和 CSI 卷均变化。旧确认返回 `409`，数据库没有销毁操作或锁，运营须重新核对目标和确认。用起始提交 `9cffe836` 的受理实现执行同一场景时收到 `202`，复现了缺少实际卷检查的行为。 |
| 受理并固定原卷后替换  | 工作器持久记录原 PVC/PV UID 与 CSI 卷句柄。替换后两次重试均报告 PVC 身份变化，持久目标保持原卷。幂等重投回读原操作，在线删除仍待确认。                                                   |
| Kubernetes 审计和文件 | 两个命名空间各只有一次测试管理员发出的 PVC DELETE，工作器 DELETE 为 0。原卷、同名替换卷和邻居卷的标记均按原字节回读。                                                                    |

最终复跑用时 118.95 秒。受理前换卷的 Workspace 为 `3998321b-c991-4b45-b03d-114f37f85334`，无销毁操作。受理后换卷的 Workspace 为 `606ef098-f9b3-401f-9298-3c9705384440`，原销毁操作为 `464abc90-64d3-4c22-8634-6e2301d35fba`。原 PVC UID 为 `7448a455-710d-49c9-8e21-2dd4f77ffb26`，同名替换 PVC UID 为 `02cd644e-fe2a-4106-b1a3-92caf3cf8eeb`。基线和候选的脱敏运行日志保存在 B 线 `evidence/ben1002-20261211`。

通过 `npm run check`。同版本 PostgreSQL 上还通过 `TestDestructionRequestHTTP` 和 `TestSameEmailIdentityIsolation`，覆盖绑定版本变化和身份隔离。 [联合测试入口](../../../apps/bento-server/internal/server/destruction_binding_kubernetes_test.go)

## 核准目标拓扑

目标门户入口、平台与沙盒跨集群部署、核准 CSI 与独立删除身份仍待验，P03 验收保持受阻。

## 历史验收记录

2026-12-11，BEN-10-02 在 B 线独立服务器上通过签名 OIDC、Bento HTTPS、PostgreSQL 与 K3s／CSI 联验。普通成员和过期确认无权锁定。受理前换卷返回 `409` 且无锁，工作器固定原卷后再次遇到同名替换时仍保持原操作待确认。审计无工作器 PVC DELETE，原卷、替换卷及邻居数据均可读。核准目标拓扑仍待验证。
