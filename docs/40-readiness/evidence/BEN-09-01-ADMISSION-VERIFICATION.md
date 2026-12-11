# BEN-09-01 准入和首次使用

## 复跑入口

将 `BENTO_AUTH_TEST_DATABASE_URL` 指向隔离 PostgreSQL 测试库，从仓库根目录运行。

```sh
go -C apps/bento-server test ./internal/server -run '^TestAdmissionHTTP$' -count=1 -v
```

## 历史验收记录

2026-12-10，BEN-09-01 在隔离 PostgreSQL 17.4 上通过实际 Server HTTPS 路由和签名测试 OIDC 验证。未准入账号登录返回 `403`。运营通过 `POST /api/v1/ops/members` 持久化身份、准入原因及操作者，重投复用原成员 ID。普通成员、无会话、跨站和未知发行方请求均被拒绝。新 Server 实例识别已准入成员，登录后门户和默认 Workspace 可用，首次打开才调用 Provider。退出后原会话失效，重投准入返回 `409`，重新登录仍返回 `403`。本轮使用环境 Provider 替身，目标发行方、真实浏览器与 Kubernetes/PVC 绑定仍待验。[HTTPS 回归测试](../../../apps/bento-server/internal/server/admission_test.go)
