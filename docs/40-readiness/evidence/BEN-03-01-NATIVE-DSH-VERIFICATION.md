# BEN-03-01 原生 DSH Web 正常使用

场景归属 BEN-A01，变更基线为 `be23049`。核对已就绪 Workspace 的门户与原生 DSH 入口、HTTP 资源、WebSocket 和固定流式回复。

## 版本与验证条件

保存记录的 [PR #62](https://github.com/thundax-lyp/bento/pull/62) 最终候选为 `9040bcbe6242`。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 隔离实验步骤与复跑入口

1. 准备本地 Docker Desktop、独占 PostgreSQL 17、Playwright Core 和 Chromium。依照 [DSH 镜像定义](../../../deploy/images/dsh/Dockerfile) 构建本仓库固定版本的镜像。为测试设置 `BENTO_AUTH_TEST_DATABASE_URL`、`BENTO_TEST_PLAYWRIGHT_MODULE`（`playwright-core/index.mjs` 的绝对路径）、`BENTO_TEST_DSH_IMAGE`，以及可选的 `BENTO_TEST_CHROMIUM`。测试只在独占库中新建并清理一个 schema。
2. 从仓库根运行：

    ```sh
    go -C apps/bento-server test -run '^TestReadyWorkspaceNativeDSHBrowser$' -count=1 -v ./internal/server
    ```

3. 查阅输出中的入口状态、页面及 WebSocket 的副本、静态资源数量、应用长连接收发帧数和绑定断言。容器由测试清理。复跑结束后停止本次实验独占 PostgreSQL。
4. 核准目标按同样的用户路径操作。记录门户签发与环境兑换、资源状态、实际 WebSocket 升级与对话结果。通过入口及 Provider 观察记录，对照 HTTP 和 WebSocket 所选的环境主机以及运行实例，并核对实际 Workspace、PVC、PV 与 Pod。归档前移除凭据、Cookie、带票据的 URL 和消息内容。

门户和环境通配域使用同站 HTTPS，如 [默认 Ingress](../../../deploy/kubernetes/platform/ingress.yaml)。浏览器从门户进入环境时需要在重定向后的原生页面发送 DSH 的 `SameSite=Strict` Cookie。

## 证据边界

本地测试预置已就绪 Workspace，用两个独立 Bento Server 进程共享 PostgreSQL，使用签名 OIDC 测试发行方、Provider 替身、真实 Chromium 和本地原生 DSH 容器。模型由固定流式响应替身提供。核准环境的 Ingress、真实 Provider 和模型仍需实测。

2026-12-10，隔离回放使用 DSH `0.2.2-rc.5`。从门户点击打开已就绪 Workspace，票据兑换返回 `303` 并跳至无查询参数的原生根页面。副本 0 返回页面 `200`，浏览器成功加载脚本和样式。副本 1 返回原生 `/api/remote.mux` 的 `101`。发送后同一连接交换双向帧，原生对话界面显示固定流式回复。后端观察和前后 Workspace 摘要确认两类请求使用同一环境主机与 DSH 实例，数据库始终只有一条 Workspace 记录。

## 历史验收记录

BEN-03-01 已在隔离双副本 HTTPS 门户上从已就绪 Workspace 打开原生 DSH。Chromium 观察到入口兑换 `303`、页面及脚本和样式 `200`、原生 WebSocket `101`。页面和 WebSocket 分别经过不同副本并落到同一绑定，原生界面展示固定流式模型的一轮回复。核准目标的入口、绑定和模型待验。
