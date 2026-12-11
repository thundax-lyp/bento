# BEN-10-02 销毁授权与原卷绑定联验

## 隔离复跑

1. 使用本轮专用 Docker K3s 节点，容器名、主机名和 Kubernetes 节点名均为 `bento-l3-ben1002`。安装 Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1。按 [容器化 K3s 的 CSI 挂载](BEN-A03-EXIT-VERIFICATION.md#容器化-k3s-的-csi-挂载) 建立共享挂载。CSI Pod 在 `default` 命名空间，用 `hostpath` 容器提供实际存储。创建 `bento-l3-ben1002` StorageClass，使用 `hostpath.csi.k8s.io`、`Immediate` 与 `Delete`。确认 CSINode 已登记驱动。
2. 构建 [验收负载](../../../scripts/acceptance/fixtures/ben-a02-provider/Dockerfile) 并导入节点 containerd，标签为 `bento-l3-ben1002-fixture:1`。按节点架构构建 [关闭观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go) 放入节点容器的 `/tmp/ben1002-fence`。开启 kube-apiserver 审计，文件为节点内的 `/tmp/ben1002-audit.jsonl`。记录 PVC `delete` 和 `deletecollection` 的 `ResponseComplete`，审计级别为 `Request`。
3. 将 `BENTO_BEN1002_KUBECONFIG` 指向隔离节点的 `default` context，将 `BENTO_BEN1002_DATABASE_URL` 指向本轮 PostgreSQL。执行 `go -C apps/bento-server test . -run '^TestDestructionBindingKubernetesHTTPS$' -count=1 -v`。入口从签名测试 OIDC 登录并在实际 HTTPS 门户调用 API。测试为两个成员开真实 RWOP 卷，使用节点观察器核对 CRI 停止和 CSI 卸载，并从 API 和数据库回读原操作。
4. 联验在两个独立命名空间执行。第一个场景在运营确认之后、受理之前替换 PVC。第二个场景使用真实受理取得持久锁，等工作器提交原目标后才替换 PVC。两处都由测试管理员先将原 PV 改为 `Retain`，再卸除旧 PVC 引用并创建同名 PVC。分配的替换 PVC 与 PV 均有新 UID。工作器专用 ServiceAccount 仅可删除当前测试目标名称下的 PVC。审计中每个场景应只有测试管理员发出的那一次 DELETE。
5. 重跑使用新建隔离集群，保留已核实的运行输出，再删除本轮节点和数据库容器及其临时资源。

## 核准目标拓扑

目标门户入口、平台与沙盒跨集群部署、核准 CSI 与独立删除身份仍待验，P03 验收保持受阻。
