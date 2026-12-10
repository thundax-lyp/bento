# BEN-09-03 运营退出联验

以包含 #43 的 `b84d3dc` 为起点，在专用 checkout 的任务分支上验证 BEN-A03 的正常退出。使用两名已准入的测试成员、一名已授权的运营人员，以及本线独立的 PostgreSQL、身份服务、沙盒集群和证据目录。确认测试成员可以被撤权，测试 Workspace 和集群由本任务独占。

## 运行

1. 部署 Bento Server、Agent Sandbox Controller、支持 `ReadWriteOncePod` 的 CSI 和仓库内的 DSH 镜像。隔离 HostPath 的 StorageClass 使用 `volumeBindingMode: Immediate` 和 `reclaimPolicy: Retain`。Provider 取得 PVC/PV UID 后才创建 Sandbox。启用 [可信回执配置](../../deploy/kubernetes/fence/receipts.yaml)。在节点运行适用的观察器，服务端身份只能读取回执。隔离 K3s HostPath 使用 [节点观察器](../../apps/bento-server/cmd/hostpath-fence/main.go) 和 [对应权限](../../deploy/kubernetes/fence/hostpath-isolated.yaml)。
2. 根据 [浏览器示例](../../scripts/acceptance/ben-a03-exit.example.json)、[绑定观察示例](../../scripts/acceptance/ben-a02-kubernetes.example.json) 和 [退出取证示例](../../scripts/acceptance/ben-a03-kubernetes.example.json) 准备外部配置。绑定观察身份可列 Pod 和回执，读取 PVC/PV。数据库观察身份只读退出记录及关闭操作关联。簇内文件校验身份可在专用测试命名空间创建、读取和删除临时 Pod，并读取绑定和 Pod 日志。
3. 门户和沙盒使用同站点的 HTTPS 域名，使原生 DSH 的 Strict Cookie 随首次跳转发送。准备一个不超过 64 KiB 的 PDF，为三名账号设置浏览器配置引用的环境变量。将观察器与本次退出关联，保持回执发布受控，直到脚本已经回读原操作的 `pending_confirmation`。隔离 HostPath 可在 Kubernetes 配置中设置 `isolatedObserverCommand`，命令从标准输入接收持久关闭目标，并在原节点上调用观察器；目标节点提供 CRI 与 CSI 事实。
4. 从仓库根目录运行下列命令。证据路径必须是新文件。

    ```sh
    node scripts/acceptance/ben-a01.mjs --operations-exit /path/to/browser.json /path/to/new-evidence.json
    ```

5. 本机可通过下列命令使用签名测试 OIDC 和 HTTPS 浏览器入口。它启动实际 Bento handler、Gateway、Kubernetes Provider 和关闭工作器。设置 `BENTO_A03_BROWSER_CONFIG`、`BENTO_A03_EVIDENCE`、`BENTO_AUTH_TEST_DATABASE_URL`、`BENTO_KUBECONFIG`、`BENTO_KUBE_CONTEXT`、`BENTO_STORAGE_CLASS`、`BENTO_DSH_IMAGE` 和浏览器配置引用的只读 DSN。测试成员固定为 `ben-a03-alice`、`ben-a03-bob`、`ben-a03-operator`。该进程应运行在能够直接访问沙盒 Pod IP 的私网中。

    ```sh
    go -C apps/bento-server test -run '^TestWorkspaceExitKubernetesBrowser$' -count=1 -v .
    ```

### 容器化 K3s 的 CSI 挂载

HostPath 容器的 `pods` 和 `plugins` 路径需要双向传播。如果 CSI Pod 因 `not a shared mount` 无法启动，在已确认归属的隔离节点容器内部给这两个路径建立独立的 bind mount 并设为 shared。用 `kubectl get csinodes` 确认驱动登记，再完成一个 `ReadWriteOncePod` PVC 的实际挂载检查。操作范围为该节点容器的 mount namespace。

## 验收和清理

核对浏览器证据中的退出操作 ID、关联关闭操作 ID、原 Pod/PVC/PV UID、CSI 卷句柄、回执时间及只读文件 SHA-256。确认旧会话和入口拒绝、WebSocket 实际关闭、运营页显示保留截止与工单渠道，第二位成员的绑定和文件内容仍一致。

簇内文件校验由临时 Pod 校验只读挂载并输出大小和摘要，脚本删除该 Pod。验收过程中保留原卷。归档后只清理当前独立测试栈及其临时资源。授权文件取回与实际销毁属于 BEN-A03 的其他验收场景。

失败时用证据的阶段和原操作定位阻断。第一次退出已撤销成员身份，复跑应使用新的测试数据库或新的专用测试成员和 Workspace，避免沿用待确认的旧操作。
