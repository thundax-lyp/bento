# BEN-01-02 登录失败验证

四项通过。真实 Keycloak 覆盖准入拒绝和服务不可用。授权码失效与重复回调按核准方式模拟，数据库和沙盒观测用于核对资源增量。相关 PR [#162](https://github.com/thundax-lyp/bento/pull/162)。

## 2026-12-14 核准范围与最终复核

用户核准失效场景采用模拟发行方、真实双 K3s 和 PostgreSQL，重复回调采用安全模拟、真实数据库及沙盒资源观测。前述 401 联验符合该范围。未使用真实授权码做失效实验，未重放真实会话。

### 重复回调与资源观测

任务分支 `89ccb92` 已含 `50ba1bb`。在受控主机的 `${EVIDENCE_ROOT}/ben0102-50ba1bb` 使用独占双 K3s v1.34.1+k3s1、PostgreSQL 17.11 临时 schema、Agent Sandbox 控制器 v1.0.10 和 CSI hostpath。平台两副本为 `805f4ec`。测试前比对本次测试与服务器归档内 Bento Server 的 Go 源码和模块文件，排序后的校验清单摘要均为 `b6d3f4e36c373389ec3cd0c8fee5dfee06b8b81fb80477cdf9b45a05ceab5cff`。

执行的是 [TestPortalLoginFailures](../../../apps/bento-server/internal/server/login_failures_test.go) 的 `CallbackReplay` 子测试。请求走进程内 HTTPS 测试门户和模拟身份服务，未经过部署的双副本。测试副本保留模拟的 `Inspect`，在 `Ensure` 接入真实 Kubernetes 分配，并在原有数据库快照处独立读取 Sandbox、Pod 和 PVC。先从空命名空间正常打开 Workspace，确认实际 Pod Ready、PVC Bound，避免用始终为空的环境证明无新增。

| 观测点             | 会话 | 准入 | 绑定 | 分配 | Sandbox / Pod / PVC |
| ------------------ | ---- | ---- | ---- | ---- | ------------------- |
| 正常打开后         | 1    | 1    | 1    | 1    | 1 / 1 / 1           |
| 首次回调成功后     | 2    | 1    | 1    | 1    | 1 / 1 / 1           |
| 两个重复回调断言后 | 2    | 1    | 1    | 1    | 1 / 1 / 1           |

首次成功返回 303。原客户端重复回调返回 400 和 `Invalid login callback`，既有会话归属不变。独立模拟客户端返回 400 和 `Invalid login state`。兑换次数未增加。以首次成功后的行内容为基准，会话、准入、默认 Workspace 和分配快照深度比较相等。整个窗口仅正常打开调用一次 `Ensure`。三个资源各一次 ADDED、零 DELETED，延迟 10 秒复读 UID 均未变。子测试通过，完整运行 34.99 秒。

在新的独占环境生成临时配置后，用 Go 1.25.3 执行 `bash build.sh` 和 `bash measure.sh`。首次预执行未传入临时数据库配置，测试未启动。修正后 `accepted/result` 记录 PASS 和 VERIFIED。对照 `accepted/initial`、`accepted/ensure`、`accepted/*.watch` 和 `accepted/final`，执行 `bash teardown.sh` 清理。原件和脚本保留在上述私有目录，`sha256sum -c SHA256SUMS` 通过，清单摘要为 `8eabe28facf4a13686f35f62d7a93db0f881293aecd4f26733ea14e7cd810bd4`。

### 后续主线影响

合入 `60b8ec9` 后，`git diff 50ba1bb 60b8ec9 -- apps/bento-server/internal/auth apps/bento-server/internal/server` 为空。Workspace 查询增加待确认重开操作读取，门户补充原卷重开提示。在 `98999f1` 以临时 PostgreSQL 17.12 重跑`TestPortalLoginFailures` 竞态测试，两轮各 8 项通过，包含正常打开及失败后访问原 Workspace。未在该版本重跑整套双集群。常驻滚动更新出现数据库初始化死锁并回退至 `805f4ec`，本结论不覆盖滚动升级或 BEN-A04 整体。

## 早期验证与复跑记录

2026-12-10 执行隔离回归，覆盖 BEN-A01 准入拒绝和 BEN-A04 登录异常。变更基线为 `50ea0c4`，初始实现为 `1859915`，随后修正了身份服务公钥响应中断的分类。

### 版本与验证条件

保存记录的 [PR #48](https://github.com/thundax-lyp/bento/pull/48) 最终候选为 `78dc6815935d`。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

### 实验步骤

测试从门户根路径进入 HTTPS `/login`，经测试发行方授权，再回到实际 Bento HTTPS 回调。发行方签发 RSA 签名令牌，保存单次授权码并校验 PKCE。Bento 使用 PostgreSQL 17 的独立 schema 保存会话、成员和 Workspace。Provider 替身记录环境分配调用。发行方、HTTPS 监听器和 schema 由测试清理。

从仓库根运行前，为测试提供仅测试用途的 PostgreSQL 连接串：

```sh
BENTO_AUTH_TEST_DATABASE_URL='<isolated PostgreSQL DSN>' \
  go -C apps/bento-server test -race -count=2 -v -run '^TestPortalLoginFailures$' ./internal/server
```

日志应列出各子用例及 `PASS`。缺少数据库连接串时测试跳过，跳过不计为验证。此次执行使用独立临时 PostgreSQL 17 实例，两轮各八个子用例通过。`npm run check` 通过。以 `timezone=UTC` 连接同一数据库后，`go -C apps/bento-server test -race -count=1 ./...` 全包通过。数据库沿用本机时区时，已有处置测试的 UTC 字符串断言失败。

### 断言与结果

| 子用例           | 输入与可观察结果                                                                                                                     |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| 未准入           | 未在当前发行方准入的主体成功兑换令牌，门户返回 `403` 并提示成员访问要求。                                                            |
| 授权码失效       | 在测试发行方清除本次实际签发的授权码，保留有效 state 与 Cookie。令牌端点返回 `invalid_grant`，门户返回 `401` 并提示重新登录。        |
| 回调重放         | 首次合法回调返回 `303`。原客户端再次访问回调返回 `400`；带原登录 Cookie 的独立客户端同样得到 `400`，均未再访问令牌端点。             |
| 身份服务断连     | 令牌端点关闭真实 HTTP 连接，门户返回 `503` 并提示重新登录。恢复后旧 state 仍被拒绝，新登录签发正确成员的会话，并可访问原 Workspace。 |
| 签名密钥不可用   | 冷缓存验签时签名密钥端点返回 `503`，门户返回服务不可用。                                                                             |
| 签名密钥响应中断 | 签名密钥端点写出成功响应头后截断正文，门户返回 `503`。                                                                               |
| 身份服务错误回调 | 带有效 state 的 `temporarily_unavailable` 回调返回 `503`，不兑换授权码，原 state 已消费。                                            |
| state 不匹配     | 在原授权码和 Cookie 下提交不同 state，返回 `400`，不访问令牌端点。                                                                   |

每次拒绝均无会话 Cookie 写入和门户重定向。无会话客户端读取或打开默认 Workspace 均得到 `401`。失败前后逐行对照 PostgreSQL 的登录会话、成员准入、Workspace 实例与卷绑定，并比较 Provider 分配调用列表。已有成员的会话和环境访问继续有效。

### 首轮目标环境缺口（历史）

A01 和 A04 现场验收仍受阻。需在核准的门户、发行方和 Kubernetes Provider 上复验四类场景，记录环境和组件版本、用户可见结果、会话及绑定快照、实际沙盒新增量与恢复结果。

### 历史验收记录

BEN-01-02 已通过隔离 PostgreSQL 和真实 Bento HTTPS 路由验证。四类登录失败均未新增会话、绑定或 Provider 分配，身份服务恢复后已准入成员可重新登录并访问原 Workspace。A01 和 A04 仍需目标环境取证。

### 2026-12-14 分项复验

**分项复验时整项尚未通过。** 本轮仅核准 BEN-A01 未获准成员拒绝和 BEN-A04 身份服务不可用。授权码失效、回调重放只核对历史记录与模拟测试。两项仍缺核准目标上可追溯的合规证据，须补齐版本、用户提示、会话和绑定前后快照及实际沙盒增量后再判定。

从 `eeb21d0` 建分支，快进至 `94d7249`。执行 `git diff --name-only 805f4ec 94d7249`，差异均在 docs 下。核对 [登录接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md)、[服务设计](../../30-designs/BENTO-SERVER-DESIGN.md) 和 [回调实现](../../../apps/bento-server/internal/auth/auth.go)，服务在准入通过后才写登录会话。

#### 模拟结果

本机临时 PostgreSQL 17 仅监听独立 Unix socket。在 `94d7249` 按上文命令执行 [TestPortalLoginFailures](../../../apps/bento-server/internal/server/login_failures_test.go)，两轮各 8 个子测试通过，未跳过。模拟失效返回 401，显示 `Authorization code is invalid or expired. Start a new login.`。模拟重复回调返回 400，显示 `Invalid login state`，兑换次数不变。分别以失败前和首次成功后为基准，会话、成员准入、默认 Workspace 与模拟 Provider 分配均无增量。未操作真实授权码或重放真实会话。

#### 核准环境实测

在受控主机的 `${EVIDENCE_ROOT}/ben0102-eeb21d0` 新建独占双 K3s v1.34.1+k3s1、Keycloak 26.8.2、PostgreSQL 17.11 和 HTTPS 入口。平台首次启动出现 kubelet socket 跨设备错误，仅重启临时平台容器，待双节点 Ready、CSI 4/4、Sandbox 控制器 1/1 和 Bento 2/2 后执行。两副本均使用 `805f4ec`，镜像 ID 为 `sha256:bd0934e5128175160cf3bc325134e5af89c1c89939bc58dd50695d72936edc3c`。独占网络使用 `https://portal.b0102.test:${PORTAL_PORT}/`，未接管常驻回环端口。Chromium 160.0.8195.19 信任本轮 CA。临时 realm 有四名用户，三名列入准入名单。

每次用新浏览器从门户首页正常登录，前后运行 `bash snapshot.sh`。下表按执行顺序记录 PostgreSQL 登录会话总数。全程准入记录 3 条，默认 Workspace 绑定、沙盒、业务 Pod、PVC 均为 0，沙盒命名空间事件为空。

| 步骤                                                             | 浏览器结果                                                                 | 会话                            |
| ---------------------------------------------------------------- | -------------------------------------------------------------------------- | ------------------------------- |
| A01 执行 `bash login.sh DENIED`                                  | 403，显示 `Member access required`                                         | 0 → 0                           |
| 受邀对照执行 `bash login.sh TARGET`                              | 回调 303，门户 200，显示默认 Workspace                                     | 0 → 1，仅 target                |
| A04 执行 `bash issuer.sh offline` 后运行 `bash login.sh CONTROL` | 503，显示 `Identity service unavailable. Start a new login and try again.` | 1 → 1，仅 target                |
| 执行 `bash issuer.sh restore` 后重新运行 `bash login.sh CONTROL` | 回调 303，门户 200，显示默认 Workspace                                     | 1 → 2，target 和 control 各一条 |

**A01 准入拒绝和 A04 身份服务不可用两项正式通过。** 故障仅中断独占入口到 Keycloak 令牌服务的上游，浏览器认证页正常。注入和恢复后均比对运行中的入口配置。两次成功登录均停在门户，未点击打开 Workspace。

执行 `bash teardown.sh` 按资源 ID 和标签清理临时容器、卷、网络、凭据和浏览器配置。常驻 Bento 2/2，回环门户端口仍监听。原件和脚本留在上述私有目录，执行 `sha256sum -c SHA256SUMS` 复核，清单 SHA-256 为 `aa1aeaf84a8fc6453e555b19f93fa9c69afa6749bd9bd3ca088880be4126ee4b`。复跑需新建独占环境和临时成员。

验后同步 `29d5036`。新增运行变化仅在 DSH PDF 导入，`git diff --exit-code 805f4ec 29d5036 -- apps/bento-server` 无差异。本次没有启动 DSH 沙盒，未重新部署 PDF 导入组件。

#### 2026-12-14 补测失效提示与实际资源增量

**模拟发行方联验通过，当时尚缺重复回调联验。** 本轮任务提交 `f5d4d75`，与主线 `29d5036` 仅差本页。复核 `git diff --exit-code 805f4ec HEAD -- apps/bento-server` 无差异。两副本运行镜像 ID 与上节一致。未修改业务代码或原有成员数据。

在受控主机的 `${EVIDENCE_ROOT}/ben0102-f5d4d75` 重建独占双 K3s v1.34.1+k3s1、Bento 2/2、PostgreSQL 17.11、Sandbox 控制器 1/1、CSI 4/4 和私有 HTTPS 入口。用 Node.js 22.23.5 固定返回失效错误，未签发真实凭据。准备三条临时准入记录。部署就绪后执行 `bash run.sh`，Playwright 1.66.0 驱动 Chromium 从门户首页正常进入登录。模拟发行方记录两次 `invalid_grant`，浏览器一次回调返回 401，显示 `Authorization code is invalid or expired. Start a new login.`。

核对 `evidence/before`、`after` 和 `delayed`。从首份快照到延迟复查共 28 秒，三次登录会话、默认 Workspace 绑定、Sandbox、业务 Pod 和 PVC 均为 0，准入记录均为 3。两次沙盒命名空间事件查询均为空。执行 `bash teardown.sh` 清理本轮临时资源，常驻服务仍为 2/2。原件与脚本在上述目录可用 `sha256sum -c SHA256SUMS` 核对，清单摘要为 `9feac3381d6d90562281eb15173c0297855306b0a105d647f34e13480f7e5942`。

本机另以临时 PostgreSQL 17.12 重跑`TestPortalLoginFailures` 竞态测试两轮，失效和重复回调均通过。重复回调只在仓库隔离测试中验证，Provider 为替身。独占集群本次只验证失效错误处理，不能证明真实 Keycloak 过期行为或重复回调下的实际沙盒增量。正式结论须核准模拟发行方的适用范围，并补齐剩余断言的合规目标证据。
