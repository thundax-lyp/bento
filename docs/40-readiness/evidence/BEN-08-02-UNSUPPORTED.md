# BEN-08-02 不支持的操作

2026-12-16，A 线。基线 `0caab47`，被测代码 `3a8e348`。按[场景](../../10-requirements/BENTO-REQUIREMENTS.md)、[服务接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md)与[后端设计](../../30-designs/BENTO-DESIGN.md)校验成员入口。原[开发记录](BEN-08-PROVIDER-DEVELOPMENT.md#ben-08-02-能力声明与拒绝)仅证明停止。记录所在版本 `9962c79` 至本轮，local_bridge.go 和 closing.go 无差异。原门户只说明停止限制，本轮补充挂起及原进程恢复提示并复测。

## 能力和实测

| 后端      | Bento 声明               | 已验应用能力                                       | 未开放                 |
| --------- | ------------------------ | -------------------------------------------------- | ---------------------- |
| OpenShell | stop=false，release=true | 分配、访问、释放、原卷重开，保留沙盒登记并更换进程 | 停止、挂起、原进程恢复 |
| E2B Embed | stop=false，release=true | 分配、访问、释放、归档后在新实例重开               | 停止、挂起、原进程恢复 |

依据[上轮独立验证](BEN-08-01-NATIVE-ATTACHMENT.md)与本轮正向对照。两端均未声明挂起或恢复进程。仅判定 Bento 暴露的能力。生产 BEN-P04 仍受阻，未验证生产容量和跨主机接管。

| 断言                 | OpenShell                                                  | E2B Embed                          |
| -------------------- | ---------------------------------------------------------- | ---------------------------------- |
| 成员门户             | 明示三项限制，无对应可见按钮，可释放                       | 同左                               |
| POST stop            | 409 provider_operation_unsupported                         | 409 provider_operation_unsupported |
| POST suspend、pause  | 各 404                                                     | 各 404                             |
| POST resume、restore | 各 404                                                     | 各 404                             |
| 每次拒绝后           | 摘要相同，原入口 200，写调用 0                             | 摘要相同，原入口 200，写调用 0     |
| 邻员与合法释放       | 邻员释放 404，访问 401；本人释放 202，旧入口 401           | 同左                               |
| 合法重开             | 保留成员、分配键与卷，更换实例与绑定版本，原会话和附件可读 | 同左                               |

路径均相对 `/api/v1/workspaces/{workspaceId}/`，由本人登录态带独立幂等键提交。仅 stop 有拒绝契约，另四个为无路由探测。Mac 的 TestCloseWorkspaceOperations 另查无 Location。合法释放首个后端确认被测试夹具丢弃，重试后库中仅一条成功关停记录，关联重开成功。

## 状态核对

[浏览器](../../../scripts/acceptance/ben-08-local-provider.mjs)逐次验证页面和 HTTP。[测试服务](../../../apps/bento-server/internal/server/local_provider_browser_test.go)在真实处理器前后查询同一隔离 schema，按成员、Workspace、分配键、实例、卷、绑定版本、closing、released、关停数、重开数顺序记录。每端五次前后共十份数组完全一致，末四项均为 false、false、0、0。每个请求期间 Ensure、Stop、Reopen 调用增量为零。摘要取日志 before 或 after 数组原文 UTF-8，不带换行。

| 轮次             | 状态 SHA-256                                                       | result.log SHA-256                                                 |
| ---------------- | ------------------------------------------------------------------ | ------------------------------------------------------------------ |
| os2，45.53 秒    | `775d56ec9a5e3fcfc073bf1a265755f21f2f76140d003875ec051fb8264e686e` | `953e440c2f132cd1fddd075f25db4d1cd948c0b58e637bdbe14dfb28f98c866b` |
| embed1，88.27 秒 | `1175dc2aa21350a640c0bf6143b38ce05f62be9fd6d4d6da97f8ff27ad9c21c9` | `dae10f7cc37f7f903a34f7fd622bb032164edb53d7618b54e9569579f0acff6a` |

## 复跑与版本

Mac Go 1.25.3，在 apps/bento-server 执行 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -o "$OUT/server.test" ./internal/server`。L2 常驻门户以 portal.dev.workspace.test 访问 18082 返回 303，直接 IP 根路径 404。本次用独立 TLS 门户 portal.env.test，按[既有入口](BEN-08-01-NATIVE-ATTACHMENT.md)适配 provider-test.mjs。每轮新建签名测试身份源、本人及邻员浏览器上下文、随机 PostgreSQL schema、独立桥接和沙盒。使用 Node 24.14.1、Playwright 1.66.0、Chromium，沿用 L1 OpenShell 0.1.6、Embed 0.32.0 与 ben0801 模板。宿主可用内存采样 20 至 22 GiB。

- OpenShell 镜像 ID `7414fef27fab5f4d4897e56b7de4e0c5e4903de7bf804c73162ac9daf88ad2e3`。Embed 运行包 SHA-256 `434f0fd4537d5a6bf2994ab1ac7bb2aa9cd7eef15bf5ff46d9b33c6f8ac233df`。
- server.test SHA-256 `23d1bb8aacc2c297cb77d3be0de17635297d6b973f09ece8651d7a69878e59e1`，浏览器脚本 `1133c6e8c48f02e156dfb8128c3e4140b0d9d1b0acffca39ca40b82f7a98deac`。含策略、桥接及启动脚本的 SHA256SUMS 自身摘要 `c7e30fd39c7e2b62c350c075e122c5c9b7bfe4207fcfdae6441aa44789899e19`。
- 受控原件在 L2 的 dev-ef664e1/e2e/evidence/BEN-08-02/0caab47-01。os1 初跑也通过，清除脚本无关改动后按 os2、embed1 串行复跑。原件保留在服务器。以下命令在原件目录执行，每次使用新目录，逐轮确认日志有 PASS、五组状态一致及成员归属，再执行清理。清理脚本复用[归属检查](../../../scripts/acceptance/run-ben-08-local.mjs)。实测两轮 OpenShell 登记已移除，Embed 列表为空，临时 socket 均已移除。

```sh
sha256sum -c SHA256SUMS
sha256sum -c RESULTS.sha256
base="$HOME/bento-dev/bento-l1/providers-1214"
id=$(date +%s)
( . "$base/os/env.sh" && node run.mjs os "os$id" )
( . "$base/os/env.sh" && node cleanup.mjs "os$id" )
( . "$base/embed/env.sh" && node run.mjs embed "embed$id" )
( . "$base/embed/env.sh" && node cleanup.mjs "embed$id" )
```
