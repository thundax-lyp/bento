# BEN-A01 隔离双集群浏览器验收

本页记录从真实门户进入原生 DSH 的隔离验收。各轮版本、环境、执行步骤与实测结果见对应章节，核准部署仍待复验。

## BEN-A01 隔离双集群与浏览器取证

2026-12-10，Bento Server 基线 `2822c14` 与浏览器验收脚本 `ddd40d7` 在两套隔离 K3s `v1.34.1+k3s1` 上复验。平台以 Traefik 3.3.6 提供 HTTPS 门户和环境通配子域，使用 Keycloak 26.8.2 与 PostgreSQL 17。沙盒使用 Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和原生 DSH `0.2.2-rc.5`。DSH 默认目录初始化在 PVC 的 `/workspace/deepseek-harness/default-workspace` 下。模型服务使用固定的 Messages 流式应答。

在同一部署上先由两位种子账号首次打开并分配各自的 RWOP PVC 与 Pod，再从正常门户完整复测八项。未准入账号的 OIDC 回调返回 403，数据库只读回两个准入成员对应的 Workspace，未发现未准入会话。两个账号各通过原生界面完成一轮对话，WebSocket 均返回 101。跨账号入口、操作查询和票据重放返回 404，WebSocket 握手被拒绝。Alice 登出返回 303，旧会话与旧应用凭据返回 401，未兑换票据返回 404，Chromium 在 64 毫秒内观测到断连。Bob 的应用仍返回 200 且连接保持。重新登录后再次读取两组 Workspace、PVC UID、PV UID 和 Pod UID，与登出前及平台数据库记录一致。 [验证记录](https://github.com/thundax-lyp/bento/pull/40)

2026-12-09，在 Server 接线基线 `6569bd5` 上，使用实际 Bento Server 处理器、独立 PostgreSQL 17、签名 OIDC 测试发行方、两个原生 DSH `0.2.2-rc.5` 进程和 Chromium 复跑浏览器脚本。Kubernetes Provider 和模型调用使用本地替身。签发和兑换入口、原生 WebSocket、会话撤销与断连均走实际 Server 路径。

六项检查通过。未准入账号不能登录或触发分配，两个账号各自进入 Workspace 并建立 WebSocket。原生 DSH 渲染了一轮模型回复。跨账号入口、操作查询、票据重放和 WebSocket 均被拒。登出关闭本账号活动连接，另一账号仍可访问。重登复用原 Workspace 和环境。数据库复核只有两条 Workspace、两条已准入会话，未准入会话为零。

## server-007 隔离预跑与入口调整后复跑

2026-12-11 在 server-007 的两套独立 K3s `v1.34.1+k3s1` 上，以 `6433f8394451e25f42cf9bb4f0807fdaf1a06fd7` 部署 Bento Server，走实际 HTTPS、签名测试 OIDC、PostgreSQL、Kubernetes Provider、HostPath CSI 和原生 DSH `0.2.2-rc.5`。模型使用固定流式夹具，按测试提示回送标记，用于验证原生页面渲染和传输。当前交付基线 `3240a71455ff2944697cde58603bea65b4d2c36a` 的部署清单与运行基线一致，Server 变化限于测试，浏览器脚本差异涉及其他验收入口和步骤返回值，A01 的八项断言一致。

| 北京时间          | 运行                      | 实测                                                                    |
| ----------------- | ------------------------- | ----------------------------------------------------------------------- |
| 11:32:30–11:35:35 | `attempt05`               | 已完成未准入拒绝、双账号分配、绑定取证和 Alice 对话，Bob 对话等待超时。 |
| 11:35:37–11:36:26 | `attempt06`               | 入口调整前复跑 8 项通过，Bob 对话恢复，Alice 登出断连 120 ms。          |
| 11:42:55–11:43:41 | `after-streaming-ingress` | 关闭入口请求体缓冲后 8 项通过，Alice 登出断连 118 ms。                  |

入口最终配置保留 HTTP/1.1 和 Upgrade，并关闭请求体与响应缓冲。完整请求体缓冲会遮蔽上传在途状态，响应缓冲可能推迟流式输出，代理升级配置会影响 WebSocket。Bob 在入口调整前的复跑已通过，前一次超时的根因仍未定位。请求体缓冲变更后的分段上传行为在同一环境独立取证。 [BEN-A02 现场记录](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-server-007-隔离预跑与复跑)

最终浏览器 JSON、两个成功日志、数据库读回与归档清单经专用 SSH 回读，使用 `sha256sum -c evidence/ben-a01-SHA256SUMS --quiet` 在归档根目录校验通过。以下仅记录实测状态和绑定关系。原件保存在 server-007 的 `/home/ser-zj/bento-dev/bento-l4/a01a02-6433f83/`。清理日志为 `evidence/cleanup.log`。

| Readiness 场景      | 调整后复跑结果                                                                                                                                                                                                                                                                                                                                                                  |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 登录和分配          | 未准入账号回调 403，数据库读回该账号 Workspace 和会话均为 0。Alice 和 Bob 的 Workspace、PVC UID、PV UID 和实例 UID 四项各不相同。Alice 重登后四项全部复用，Bob 的四项保持一致。                                                                                                                                                                                                 |
| 原生 DSH Web 和隔离 | 两位账号原生 DSH 页面均显示独立对话标记，WebSocket 均为 101，各记录 59 帧。跨账号入口及操作查询均返回 404，响应与查询不存在资源一致。票据重放返回 404，目标 WebSocket 握手被拒。Alice 登出返回 303，旧门户会话和应用访问返回 401，未兑换票据返回 404，活动连接在 118 ms 内关闭。Bob 的合法查询、应用访问和原连接保持可用，应用返回 200。Alice 重登建立的新 WebSocket 返回 101。 |

| 原件                                            | SHA-256                                                            |
| ----------------------------------------------- | ------------------------------------------------------------------ |
| `evidence/ben-a01-attempt06.json`               | `2d8b0a5f289eab56353ea8ac7d04bc03073776c4850527092717cda18a488d30` |
| `logs/ben-a01-attempt06.log`                    | `a138c2af6f4c3eec7ffa5ac4492372303b7d987858be494c48db8fd46b923c67` |
| `evidence/ben-a01-after-streaming-ingress.json` | `d67e94216baba7b76768b33f2a0424fe4a062b96fb7c44427854414a929ae3f3` |
| `logs/ben-a01-after-streaming-ingress.log`      | `7fdb2153601a12da9b7e497d9f8dd080b39edd780a7e755c365ccaffae74f810` |
| `evidence/ben-a01-database.txt`                 | `bdf059e4533d8b6650c82e17983e6eff4af2ae9c266915ec2ec5814d921fc656` |

## 复跑

1. 按[双集群装配](BEN-06-01-DUAL-CLUSTER-VERIFICATION.md#装配平台与沙盒)部署本轮独占的两套集群，记录候选提交、镜像摘要及实际入口配置。准备两个新准入成员和一个可完成 OIDC 认证但未准入的账号。Chromium 须信任门户、OIDC 和环境通配子域的证书。使用原生 DSH，隔离环境的模型应能流式回送脚本每轮生成的标记。
2. 在沙盒 context 安装 [A01 只读观察身份](../../../deploy/kubernetes/acceptance/binding-reader.yaml)，生成短时 kubeconfig。按[观察器示例](../../../scripts/acceptance/ben-a02-kubernetes.example.json)设置 context 和 namespace，将其路径写入浏览器配置的 `bindingCommand`。A01 只调用 `binding`，需要读取 Pod、PVC 和 PV。
3. 从[浏览器配置示例](../../../scripts/acceptance/ben-a01.example.json)复制配置到仓库外，设置 HTTPS 地址、`playwrightModule`、必要时指定 `chromiumPath`，并设 `isolated: true`。按示例通过进程环境传入账号凭据。首次分配使用空白成员，便于从实际打开操作取得 Bob 的查询路径。复用已就绪成员时，将 Bob 自己的操作路径填入 `bobOperationPath`。
4. 从仓库根运行以下命令，输出路径需尚未存在。核对日志八个 PASS，以及 JSON 的 `scenario: BEN-A01`、`mode: isolated` 和 `result: passed`。复核两个绑定在重登前后的身份关系及 WebSocket 状态。

    ```sh
    node scripts/acceptance/ben-a01.mjs <config.json> <new-evidence.json>
    ```

5. 在独立测试数据库用只读身份复核 `default_workspace` 和 `bento_login_sessions`。用本轮两个准入成员 ID 核对 Workspace 和绑定，针对未准入主体在本轮隔离成员范围内查零 Workspace 和零会话。结合沙盒 Pod 和 PVC 清单确认资源只对应已准入成员。保存 JSON、运行日志、数据库与集群只读核对结果及 SHA-256 清单，清理本轮独占资源。

目标双集群仍需核准门户与通配子域 TLS、OIDC、模型、私网路径、只读权限及流式入口配置，并在实际目标部署重新执行两条场景。

## 历史验收记录

- **BEN-A01 登录和分配**。受邀账号准入、未获准账号拒绝、双账号分别绑定 Workspace/PVC/实例、登出旧会话失效且重登找回原 Workspace。 隔离双集群复跑已验证未准入零记录、双账号分配及重登原绑定。目标双集群的身份、PVC 和实例仍待验收。

- **BEN-A01 原生 DSH Web 和隔离**。从门户进入原生页面并完成一轮对话。跨账号入口、状态查询和应用长连接被拒，合法访问仍可用。 隔离 HTTPS 入口调整后已复验双账号原生 DSH 对话、跨账号拒绝与登出断连。目标入口、模型和长连接仍待验收。
