# BEN-07-01 运营退出与后端观测联验

## 范围与环境

C 线从 `a87fc49c73aff436307495c55f812da49f93797f` 开始，任务分支为 `codex/ben-07-01-operations-evidence`。验收范围为 A04 的 BEN-07-01 开发阶段。使用独占 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和 PostgreSQL 17.11，实际运行 Bento 服务路由、关停 Worker、Kubernetes Provider 和节点围栏观察器。Chromium 通过回环 HTTPS 与签名测试 OIDC 建立 Bento 会话。

Provider 核对原写入进程和卷卸载后，Worker 在原关停事务写入释放确认时间。只读查询沿当前退出关联定位对应关停，并校验成员、分配键、模板、原实例、版本及卷。已有成功关停记录缺该时间时返回空值。已撤权成员的会话不能查阅运营结果。

## 复验

1. 按 [原成员退出联验](BEN-A03-EXIT-VERIFICATION.md) 准备独占数据库、K3s 节点、RWOP 卷存储类、节点围栏观察器和浏览器配置。数据库会话使用 UTC。Go 测试与 `psql` 观察器连接同一库，后者的连接串使用 libpq 支持的参数。节点观察器在 Chromium 读到待确认结果之后才为本次隔离运行发布回执。
2. 在 [浏览器配置](../../../scripts/acceptance/ben-a03-exit.example.json) 的 `operationsExit` 中添加以下配置。审计命令从退出操作关联的关停记录读取操作者、对象、状态和时间，与 Chromium 收到的查询结果比对。测试角色使用 `ben-a03-operator`。

    ```json
    {
        "dispositionAudit": {
            "actorId": "ben-a03-operator",
            "command": [
                "node",
                "scripts/acceptance/ben-a03-kubernetes.mjs",
                "/absolute/path/to/exit-kubernetes.json",
                "exit-audit"
            ]
        }
    }
    ```

3. 设置独占的连接参数并运行 [真实 Provider 浏览器入口](../../../apps/bento-server/exit_kubernetes_browser_test.go)。使用新证据路径。关闭可选的销毁步骤。

    ```sh
    go -C apps/bento-server test -run '^TestWorkspaceExitKubernetesBrowser$' -count=1 -v .
    npm run check
    ```

## 2026-12-11 联验结果

`TestWorkspaceExitKubernetesBrowser` 四项检查在 29.47 秒内通过。Chrome 158.0.8127.108 通过签名测试 OIDC 登录。成员由正常门户发起 Workspace 分配。运营点击「核对并退出」和「确认退出」得到 HTTPS `202`，随后查询 `200`，原操作待确认，页面显示「待确认」，`lastObservedAt` 为 `null`。确认完成后，处置查询和同一原操作均返回 `200`，页面显示「保留中」及确认时间，原操作和查询的 `writeReleased` 均为 `true`。

| 证据                   | 隔离运行值                                                                                        |
| ---------------------- | ------------------------------------------------------------------------------------------------- |
| 审计操作者与成员       | `ben-a03-operator` 和 `ben-a03-alice`                                                             |
| Workspace 及查询路径   | `/api/v1/ops/workspaces/a804cbfc-8e5c-46d0-8dc1-74d93bbfefec/disposition`                         |
| 原退出操作及回读路径   | `/api/v1/operations/817f1fe1-532e-45bd-a656-128427659a32`                                         |
| 关联关停操作           | `0dda920d-bd98-474f-9668-d82ee64f0623`                                                            |
| 原 Pod UID             | `df5d1c35-e2c0-4b03-85ec-fcdbb008baf3`                                                            |
| 原 PVC / PV UID        | `cada5b3d-7f75-4be8-a7c6-698dc32a15f7` / `fc40f14b-d4c1-421f-8a52-850aede0d03c`                   |
| 原 CSI volume handle   | `c14af107-f510-11f1-9897-5678b4764d41`                                                            |
| CRI 与 CSI 联合观测    | `2026-12-11T03:13:16.737870796Z`，原 Pod 已不存在，原卷仍绑定，没有写入 Pod                       |
| 关停事务确认及页面显示 | `2026-12-11T03:13:20.679322Z`，与 PostgreSQL 审计的 `2026-12-11T03:13:20.679322+00:00` 为同一时点 |

## 隔离环境调整

Docker Desktop 空间低于 K3s 默认 Pod 驱逐阈值时，首次运行在原 Pod 就绪前遭驱逐。复跑降低了独占节点的存储驱逐阈值。HostPath CSI 精简清单省去了独立健康探测容器，本轮去掉了依赖该容器的 HTTP livenessProbe，并补齐相同版本的 attacher 与 provisioner RBAC。节点容器 hostname 与 K3s 节点名一致，节点观察器按真实 CRI 和 CSI 日志确认释放。

BEN-07-01 脚本由 `dispositionAudit` 显式启用。原 `runOperationsExit` 函数与起始提交逐字比较一致，缺少该参数时沿用原入口。Docker Desktop 宿主无法直达 Pod IP，本轮联验覆盖门户到 Provider 的分配和关停，原 A03 的 DSH 会话及 PDF 流程在该网络条件下未完成。

## 回归边界

`TestDispositionEvidenceBrowser`、`TestWorkspaceExitBrowser` 和 `npm run check` 通过。

`TestAdmissionHTTP/WorkspaceDisposition` 的替换 Workspace 分配调用次数断言在候选与基线均失败。基线通过 Go overlay 恢复本次涉及的四个 Go 文件，用独立 PostgreSQL 库执行 `go test -race -count=5 -run '^TestAdmissionHTTP/WorkspaceDisposition$' .`，五次都记录同一替换分配键的两次 Ensure 调用。并行运行不同测试包共用一个测试库时出现一次 auth migration 冲突，串行复跑 auth 通过。

A04 核准环境的实际部署拓扑、运营角色、在线删除及 CSI 回收、容量与备份留待验收。
