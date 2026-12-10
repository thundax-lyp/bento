# BEN-01-02 登录失败验证

2026-12-10 在独立 Bento checkout `/Volumes/storage/workspace/bento` 执行。起点为合并 #47 的 `50ea0c4`。实现提交为 `1859915`。验收阶段为 BEN-A01 准入拒绝与 BEN-A04 登录异常的本地实现回归。

## 拓扑与执行

测试从门户根路径进入 HTTPS `/login`，经测试发行方授权，再回到实际 Bento HTTPS 回调。发行方签发 RSA 签名令牌，保存单次授权码并校验 PKCE。Bento 使用 PostgreSQL 17 的独立 schema 保存会话、成员和 Workspace。Provider 替身记录环境分配调用。发行方、HTTPS 监听器和 schema 由测试清理。

在任务 checkout 中，为测试提供仅测试用途的 PostgreSQL 连接串：

```sh
BENTO_AUTH_TEST_DATABASE_URL='<isolated PostgreSQL DSN>' \
  go -C apps/bento-server test -race -count=2 -v -run '^TestPortalLoginFailures$' .
```

日志应列出各子用例及 `PASS`。缺少数据库连接串时测试跳过，跳过不计为验证。此次执行使用独立临时 PostgreSQL 17 实例，两轮各七个子用例通过。`npm run check` 通过。以 `timezone=UTC` 连接同一数据库后，`go -C apps/bento-server test -race -count=1 ./...` 全包通过。数据库沿用本机时区时，已有处置测试的 UTC 字符串断言失败。

## 断言与结果

| 子用例           | 输入与可观察结果                                                                                                                     |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| 未准入           | 未在当前发行方准入的主体成功兑换令牌，门户返回 `403` 并提示成员访问要求。                                                            |
| 授权码失效       | 在测试发行方清除本次实际签发的授权码，保留有效 state 与 Cookie。令牌端点返回 `invalid_grant`，门户返回 `401` 并提示重新登录。        |
| 回调重放         | 首次合法回调返回 `303`。原客户端再次访问回调返回 `400`；带原登录 Cookie 的独立客户端同样得到 `400`，均未再访问令牌端点。             |
| 身份服务断连     | 令牌端点关闭真实 HTTP 连接，门户返回 `503` 并提示重新登录。恢复后旧 state 仍被拒绝，新登录签发正确成员的会话，并可访问原 Workspace。 |
| 签名密钥不可用   | 冷缓存验签时签名密钥端点返回 `503`，门户返回服务不可用。                                                                             |
| 身份服务错误回调 | 带有效 state 的 `temporarily_unavailable` 回调返回 `503`，不兑换授权码，原 state 已消费。                                            |
| state 不匹配     | 在原授权码和 Cookie 下提交不同 state，返回 `400`，不访问令牌端点。                                                                   |

每次拒绝均无会话 Cookie 写入和门户重定向。无会话客户端读取或打开默认 Workspace 均得到 `401`。失败前后逐行对照 PostgreSQL 的登录会话、成员准入、Workspace 实例与卷绑定，并比较 Provider 分配调用列表。已有成员的会话和环境访问继续有效。

## 目标环境验收

A01 和 A04 现场验收仍受阻。需在核准的门户、发行方和 Kubernetes Provider 上复验四类场景，记录环境和组件版本、用户可见结果、会话及绑定快照、实际沙盒新增量与恢复结果。
