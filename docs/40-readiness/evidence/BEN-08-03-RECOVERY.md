# BEN-08-03 后端连接或恢复异常

2026-12-16，基线 `b1f5e50`。按[需求](../../10-requirements/BENTO-REQUIREMENTS.md)在核准的构建机和独立测试门户验证。常驻版本 `ef664e1` 的 HTTPS 门户端口返回 303。实测使用新建 TLS 门户、签名测试身份、本人和邻员两个 Chromium 上下文、独立 PostgreSQL schema、专用桥接、目录和沙盒。共享服务未切换。BEN-P04 仍受阻。

## 版本与复用

- [开发记录](BEN-08-PROVIDER-DEVELOPMENT.md)给出代理断链和丢回执方法。此前未单独断开转发隧道，不能沿用 Gateway 结论。
- [独立文件和撤权](BEN-08-01-NATIVE-ATTACHMENT.md)分轮验证了根文件、三档附件和退出撤权。相较 ef664e1，Embed 归档上限及摘要检查有变更。本轮把根文件、原生附件、会话与故障串联，沿用撤权及大文件独立结论，未叠加并发退出或大文件传输。
- [操作限制](BEN-08-02-UNSUPPORTED.md)的 3a8e348 至基线 apps 和 scripts 无差异。旧二进制和脚本校验通过。原提示仅列不支持的操作，本轮补充重连后核对文件和会话、原进程可能中断、更换实例后不会延续。门户不推断进程仍在运行。实际结果按下表判定。
- 复核 OpenShell 0.1.6、Embed 部署配置 0.32.0、模板 ben0801，OpenShell 镜像 ID 与 Embed 运行包 SHA-256 均与上轮一致。构建机使用 Go 1.25.3 在 apps/bento-server 执行 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -o "$OUT/server.test" ./internal/server`。含本轮提示的二进制两端 SHA-256 均为 `c07a6e82701a38094dc7443a586623ac41b573a905e7ed7ff9bd1fe2e4378e5c`。Node 24.14.1。

## 断言与实测

| 观测           | OpenShell                                                                      | E2B Embed                                            |
| -------------- | ------------------------------------------------------------------------------ | ---------------------------------------------------- |
| 健康与隔离     | Gateway Ready，转发根路径健康检查，成员 200，邻员 401                          | 实例 running，应用根路径健康检查，成员 200，邻员 401 |
| 专用故障       | 先断 Gateway TCP 代理，恢复后单独关闭本轮 forward 并暂停重建，Gateway 仍 Ready | 断应用 TCP 代理，管理接口保留                        |
| 故障期         | 两次均 backend_unavailable，门户显示环境后端暂不可用，成员 502，邻员 401       | 同左，单次中断                                       |
| 再授权         | 两次重新进入均 303，原绑定、原会话、根文件及附件可读                           | 同左，单次重连                                       |
| 受控释放与重开 | 202，旧访问 401，重开 303，沙盒登记保留，运行实例更换                          | 202，旧访问 401，重开 303，归档恢复至新实例          |
| 未知结果       | 丢首次释放确认，同键同操作，释放与重开各一条                                   | 同左，另丢首次创建成功响应，初建和重开总共两次创建   |

测试用拒绝 stop 的只读前后快照比对数据库。重连前后成员、Workspace、分配键、卷、实例和版本六项相同。替换后前四项相同，实例和绑定版本均变化。独立根文件只在首次观测时写入，后续只读。重开后还核对 DSH 会话 ID、标题和原生附件摘要。进程按实例、PID 和 /proc 启动时刻联合判读，覆盖本轮 DSH 运行进程，不外推任意任务。

- OpenShell os4，79.95 秒通过。两次重连 MainThread 119/134 启动时刻均为 181755282/181755288，重开后同 PID 变为 181760982/181760988。根文件 SHA-256 `f248d3f94bc06eb30393758c83cfdf993b8b0d257f0c1f15bc1280c364ac7208`。
- E2B em1，96.05 秒通过。重连 MainThread 1523/1534 启动时刻保持 2832/2858，新实例中为 1529/1540 和 2730/2754。根文件 SHA-256 `c59b3b334a3d76955c400ce9c5fc6d09f3dbb61e67afea74fe094675e9d19de1`。

两端均只在原实例重连观察到进程延续。未验证未归档实例意外丢失、介质损坏、跨节点生产切换、灾难恢复或任意运行中任务续跑。

## 原件与复跑

`${EVIDENCE_ROOT}/BEN-08-03/b1f5e50`。使用本轮 FINAL.sha256 核对定版脚本和二进制，清单摘要 `ac3a3235a2b1d988dbd6b8bf1a5345a1a4f987e715fe46b5b331b902923c68e5`。RESULTS.sha256 覆盖两轮门户日志、桥接日志和快照检查器，摘要 `afa7df2177e291cec61940132cef44efaddd50b7cb5d3edd61a27cb0be6921bc`。os1、os2 因测试目录和页面上下文失败，os3 未限定只写一次，均不计入。已按绑定清理，Embed 列表为空，无残留 socket。

在原件目录串行执行。检查日志 PASS 和进程快照，清理脚本核对本轮归属。

```sh
sha256sum -c FINAL.sha256
sha256sum -c RESULTS.sha256
node verify.mjs os4
node verify.mjs em1
base="${PROVIDER_ROOT:?}"
id=$(date +%s)
( . "$base/os/env.sh" && node run.mjs os "os$id" )
node verify.mjs "os$id"
( . "$base/os/env.sh" && node cleanup.mjs "os$id" )
( . "$base/embed/env.sh" && node run.mjs embed "em$id" )
node verify.mjs "em$id"
( . "$base/embed/env.sh" && node cleanup.mjs "em$id" )
```

## 2026-12-16 门户恢复提示

基于 `4a3f2f6cff3fcf5b443879a9302eb70414eb1dbd` 的本次增量回归通过。原卷重开的 HTTP 测试核对了绑定摘要。Chromium 使用构造的摘要验证当前绑定与替换实例重开的提示，并确认后端不可用时不显示恢复提示。页面说明文件与会话尚未逐项核实。本轮未向 DSH 逐项查询，也未重跑两种真实后端。

使用独占空白 PostgreSQL 17.12 测试库，配置 `BENTO_WORKSPACE_TEST_DATABASE_URL`，确认专项执行且无跳过。浏览器测试需配置 `BENTO_TEST_PLAYWRIGHT_MODULE` 和 `BENTO_TEST_CHROMIUM`。

```sh
go -C apps/bento-server test -race -count=1 -v -run '^(TestReopenReservesAndPublishesOriginalVolume)$' ./internal/workspace
node scripts/acceptance/portal-recovery.mjs
```
