# C 线 DSH Web 入口验收

本线覆盖 BEN-03-01 和 BEN-01-03 的环境入口与应用连接。基线为 `8563359`，开发 checkout 为 `/Volumes/storage/workspace/bento-c`，分支为 `codex/dsh-web-gateway`。

## 集成接线

- 在门户注册 `POST /api/v1/workspaces/{workspaceId}/access` 到 `Gateway.Access`，返回 `entryUrl`。在环境虚拟主机上使用 `Gateway.ServeHTTP`。
- `Identity` 从 A 线读取已验证的门户身份。将成员和登录会话 ID 一并交给 `Active` 检查。登出先撤销登录会话，再同步调用 `CloseSession` 关闭该会话的 HTTP 流与已升级连接。
- `Ready` 接入 B 线按成员及 Workspace 查询的当前就绪绑定，提供环境域名、实例 ID、绑定版本、DSH 私有源站和启动凭据。绑定变更须采用新版本。目标部署通过 `Transport` 配置私有入口的受信 TLS。启动 DSH 时将该环境域名加入 `--trusted-host`，供 DSH 自身校验 HTTP API 和长连接。
- 入口票据在当前进程内单次消费，有效期一分钟。环境 Cookie 在单个环境主机有效，服务端会话最长八小时并随门户会话撤销失效。重启后重新签发入口。多副本共享状态与跨副本断连另行验证。

## 验证

```sh
npm ci
npm run check
go -C apps/bento-server test -race -count=10 ./internal/gateway
```

回归测试覆盖两账号归属、并发重放、错误环境主机、旧绑定、跨站 WebSocket 握手、SSE 透传以及登出后的访问拒绝和活动 WebSocket 关闭。另一账号的活动连接保持可用。

原生协议固定使用 DSH `0.2.2-rc.5`，源码提交 `9c2670d3bce5275e0d1610272958121af87787bb`。在隔离的 DSH Home 启动 `dsh web --no-open --port 0 --trusted-host a.apps.bento.example`，将启动 URL 通过进程环境 `BENTO_C_DSH_URL` 传给以下命令。启动 URL 是临时凭据。

```sh
go -C apps/bento-server test -v -count=1 -run '^TestNativeDSH$' ./internal/gateway
```

本地实测通过原生首页 HTTP 200、`/api/remote.mux` HTTP 101 和 Chromium 一轮对话。浏览器从 HTTPS 门户获取入口，在环境域名兑换并打开原生页面，发送消息后渲染本地模型替身返回的文本。门户会话与就绪绑定使用替身，模型请求发往回环地址。

三线合流后，用真实 OIDC 与 Kubernetes 环境重复验证门户准入、Workspace 绑定、浏览器对话和两个账号的登出隔离，再更新 Readiness。
