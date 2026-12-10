# BEN-06-05 后端管理入口和管理网络故障

适用 BEN-A04、BEN-P01。任务 checkout 为 `/Volumes/storage/workspace/bento`，基线为 #71（`de2f279`）。复用 [#60 的创建对账](BEN-02-03-CREATE-RUNBOOK.md)和 [#64 的双集群部署装配](BEN-06-01-DUAL-CLUSTER-RUNBOOK.md)。本线授权限任务分支、PR 与本机临时部署。

## 隔离复跑

1. 在仓库根目录运行 `node scripts/acceptance/ben-06-05-management-outage.mjs <仓库外的新证据文件.json>`。需要本地 Docker Desktop、Go、Node.js、OpenSSL、kubectl 和访问镜像仓库。脚本从当前代码构建 Bento Server 与验收应用，创建带独立随机前缀的双 K3s、PostgreSQL 和临时网络。管理网使用 `172.29.105.0/24`，如与现有网络冲突，Docker 创建会失败。
2. 平台用 #64 的 Deployment、Service、配置和 Secret 装配，隔离环境缩至单副本。临时 HTTPS 代理将请求送到 Bento Service。测试向 PostgreSQL 写入三个短期 Bento 登录会话，从正常门户路由访问，使用本地 OIDC 发现端点和 #60 的应用替身。
3. 沙盒使用 Agent Sandbox、真实 Kubernetes API 与短期 Provider 身份。管理入口是独立容器内的 TCP 监听进程，透传到沙盒 API 并保留 API 证书校验。独立的应用网直接路由到沙盒 Pod IP。独立观察走沙盒节点自身的 API，故障期间仍可检查 PV、PVC、Sandbox、Pod 和 API 审计。
4. 先完成一位用户的原操作与 Gateway 授权，建立认证事件流，并在其挂载卷写入标记。停止管理入口进程时，让第二位用户发起分配。恢复原监听进程后查询原 `Location` 完成。第三位用户的资源先落入沙盒集群，平台尚未确认绑定时，断开平台节点的管理网接口，保持监听进程运行。重新接网后查询原 `Location`，核对原资源和原挂载数据。
5. 故障期间验证受信 Provider API 调用失败、操作可查且仍待确认、同键重投复用、未确认 Workspace 无入口。核对数据库预留、独立观察到的资源 UID 和 Provider 创建审计。在故障开始至少 11 秒后，核对故障前建立的同一 Gateway 事件流是否仍收到新事件。恢复后核对数据库绑定、资源总数、UID、文件标记、同键回执和 Gateway 应用响应。脚本写出场景证据及清理结果。

## 证据边界

隔离环境使用 K3s 预配 hostPath RWO 卷、一个 Bento 副本、预置会话与验收应用。两条故障都针对管理路径。应用直连探测、已建立的 Gateway 事件流与已就绪用户的新 Gateway 请求分别取证。Gateway 在管理失联时重新核验绑定，因此正常私网传输本身不足以签发新入口或放行新请求。

核准目标的实际管理入口和网络策略、生产存储与原生 DSH、真实身份入口以及原生长连接行为仍需目标取证。目标验收保持受阻。
