# BEN-A01 隔离双集群浏览器验收

本页记录两轮从真实门户进入原生 DSH 的隔离验收。各轮版本、环境、执行步骤与实测结果见对应章节，核准部署仍待复验。

## BEN-A01 隔离双集群与浏览器取证

2026-12-10，Bento Server 基线 `2822c14` 与浏览器验收脚本 `ddd40d7` 在两套隔离 K3s `v1.34.1+k3s1` 上复验。平台以 Traefik 3.3.6 提供 HTTPS 门户和环境通配子域，使用 Keycloak 26.8.2 与 PostgreSQL 17。沙盒使用 Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和原生 DSH `0.2.2-rc.5`。DSH 默认目录初始化在 PVC 的 `/workspace/deepseek-harness/default-workspace` 下。模型服务使用固定的 Messages 流式应答。

在同一部署上先由两位种子账号首次打开并分配各自的 RWOP PVC 与 Pod，再从正常门户完整复测八项。未准入账号的 OIDC 回调返回 403，数据库只读回两个准入成员对应的 Workspace，未发现未准入会话。两个账号各通过原生界面完成一轮对话，WebSocket 均返回 101。跨账号入口、操作查询和票据重放返回 404，WebSocket 握手被拒绝。Alice 登出返回 303，旧会话与旧应用凭据返回 401，未兑换票据返回 404，Chromium 在 64 毫秒内观测到断连。Bob 的应用仍返回 200 且连接保持。重新登录后再次读取两组 Workspace、PVC UID、PV UID 和 Pod UID，与登出前及平台数据库记录一致。 [验证记录](https://github.com/thundax-lyp/bento/pull/40)

2026-12-09，在 Server 接线基线 `6569bd5` 上，使用实际 Bento Server 处理器、独立 PostgreSQL 17、签名 OIDC 测试发行方、两个原生 DSH `0.2.2-rc.5` 进程和 Chromium 复跑浏览器脚本。Kubernetes Provider 和模型调用使用本地替身。签发和兑换入口、原生 WebSocket、会话撤销与断连均走实际 Server 路径。

六项检查通过。未准入账号不能登录或触发分配，两个账号各自进入 Workspace 并建立 WebSocket。原生 DSH 渲染了一轮模型回复。跨账号入口、操作查询、票据重放和 WebSocket 均被拒。登出关闭本账号活动连接，另一账号仍可访问。重登复用原 Workspace 和环境。数据库复核只有两条 Workspace、两条已准入会话，未准入会话为零。

复测命令为 `node scripts/acceptance/ben-a01.mjs <config.json> <new-evidence.json>`。在沙盒集群以 `kubectl apply -k deploy/kubernetes/acceptance` 部署只读观察身份，并为其生成短时 kubeconfig。设置浏览器配置的 `bindingCommand`，复用 Kubernetes 观察器的 `binding` 命令。脚本核对两账号分别绑定不同的 Workspace、PVC、PV 和实例，并在重登后再次读回同一绑定。隔离部署设置 `isolated: true`。目标双集群仍需提供核准的门户和通配子域 TLS、OIDC 测试账号、平台到沙盒私网连通和只读观察权限。 [验收脚本](../../../scripts/acceptance/ben-a01.mjs) · [配置示例](../../../scripts/acceptance/ben-a01.example.json) · [观察身份](../../../deploy/kubernetes/acceptance/binding-reader.yaml)
