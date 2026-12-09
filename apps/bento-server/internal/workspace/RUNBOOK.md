# B 线 Workspace 验收

基线为 `8563359`。范围为 BEN-02-01 首次打开和 BEN-01-03 操作归属。

- 集成时执行 `workspace.Schema`，装配 PostgreSQL、`Service.Register` 和 Agent Sandbox v1.0.10 的 `environment.Kubernetes`。使用专用 kubeconfig 和独立命名空间。身份需要读写入时使用的 PVC、Sandbox（创建与查询），以及查询 PV、Pod 和执行容器内启动凭据读取的权限。
- 在独立集群安装 [Agent Sandbox v1.0.10](https://github.com/kubernetes-sigs/agent-sandbox/releases/tag/v1.0.10)，选择支持立即绑定及 ReadWriteOncePod 的 CSI StorageClass。单节点开发可单独用立即绑定的 ReadWriteOnce StorageClass。构建 `docker build -t bento-dsh:0.2.2-rc.5 runtimes/dsh` 并将镜像加载至测试节点。
- 固定 DSH 0.2.2-rc.5。Pod IP 和端口由 adapter 注入，环境域名作为 DSH 受信 Host。启动探针检查实际挂载，TCP 探针检查监听，发布绑定前还须读到启动器写入 `/run/bento/launch-token` 的令牌。集成环境须验证平台能经私有网络访问 Pod IP 和端口，以及环境域名的 HTTPS 路由。
- 两个成员分别打开并轮询操作至成功，记录各自 Workspace、PVC UID、PV 和 Pod UID。并发重投核对同一操作和资源，跨成员查询返回 404。通过预置错绑或暂停 DSH 启动确认入口保持关闭。验收后按独立命名空间和本次 PV 清单清理。
