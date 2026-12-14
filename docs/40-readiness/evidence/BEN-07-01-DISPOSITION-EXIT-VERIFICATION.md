# BEN-07-01 运营退出与后端观测联验

在线删除与容量回收以本轮样本和 HostPath 分配记录为限。物理空间释放、备份处置分别核对，不能由卷对象消失推定。相关 PR [#163](https://github.com/thundax-lyp/bento/pull/163)。

## 2026-12-14 A04 正式验收

**BEN-07-01 通过。** 用户经 MASTER 单项核准独占双 K3s 上的测试运营角色查询异常、授权退出、回读审计及本轮临时样本的处置分项。按[需求](../../10-requirements/BENTO-REQUIREMENTS.md)和[接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md)，以状态页、原操作、实际资源与数据库记录一致为判据。缺回执时不能推定成功。此次重新实测，未沿用下方 C 线结果。

### 版本和复跑

运行 `ben0701-b02b08e`，仓库 `thundax-lyp/bento` 提交 `b02b08e5f3219a86432f8c5810e00f4c36c0a150`。执行 `git archive HEAD apps/bento-server deploy scripts/acceptance`，两端归档 SHA-256 均为 `82079acb186a0ba576ce7d994a04fbf551a22b9f5b147c7fd7e57daa244184a4`。Go 1.25.3、CGO 关闭，从 `apps/bento-server` 构建主程序和两个节点观察器。使用已有原生 DSH 0.2.2-rc.5 层，按[镜像定义](../../../deploy/images/dsh/Dockerfile)覆盖启动和 PDF 文件。实际 Pod 中 client、host 摘要前缀分别为 `78e70b894a01`、`26933292fd5b`，与 #159 后的源码一致。

- 两个 Server 的镜像 ID 均为 `sha256:9a60e1f0fa4b7a7898ef12168eee7d8baa47b55c53fc9aee5d4b71ed25701eca`，逐个读取程序 SHA-256 均为 `32dc84ac97b9e07fc333ac78bf743c60788fbe5704997ca320101571602ee929`。DSH 镜像 ID 为 `sha256:1594a380077f6411ab700f21d14696608fabb9043c16e8c4711e01785aa258e7`。
- 独占平台和沙盒 K3s v1.34.1+k3s1、PostgreSQL 17.11、Keycloak 26.8.2、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、1 GiB RWOP、HTTPS、Chromium 160.0.8195.19。首轮节点尚未注册，待两节点 Ready 后设置挂载传播并部署。第一副本 Ready 再扩至两个，均无重启。首次登录遇到 Keycloak 必填邮箱，补齐测试资料后重试成功。
- 受控运行目录保存 `build.sh`、`boot.sh`、`deploy.sh`、`second.sh` 和浏览器驱动 `run.mjs`（SHA-256 `cf512e521d89ed31d45e8c45204bd748080990805afc006d2d82512dd5f00893`）。仅验收人员可访问。复跑另建空库、独占集群和新成员，按下列顺序替换所有 ID，禁止重放旧样本。操作依据为[运营页面](../../../apps/bento-server/internal/web/disposition.html)和[处置查询](../../../apps/bento-server/internal/workspace/disposition.go)。以下时间均为 UTC，按状态回读，无时延达标断言。

### 观测与结果

1. 成员门户打开 Workspace，首次创建待确认，分配期间先由独立运营会话查到初始化中，重查同一分配操作 `710ddc0c-2b62-44ec-a347-9f7c1ed4490c` 后实际进入 DSH。成员申请销毁返回 201，申请 `4c483882-da8c-4789-9729-68a044ace2df`。原 Pod 写入临时标记 `/workspace/b0701.txt`。运营通过独立 Keycloak 会话从门户打开 `/ops/disposition`，按 Workspace `cd0bf341-c23a-4bd3-a98f-485b585d7ca0` 查询，归属 `b0701-target`。绑定后实例 `cc8e7061-d315-47d6-b824-0f30d0463930`、PVC/PV UID `206be407-a04c-4542-98f9-6979bbc7df66` / `812b1d65-9811-4a78-9512-3380ba543823` 与集群一致。
2. `bash run.sh OPERATOR <workspace> exit` 填写原因并确认退出，202 后按原 ID `4b45c767-90ca-4e80-898a-9bd93f29e5e1` 两次 GET 均为 200。07:27:58.037064 撤权。暂缓 Fence 回执，原 Pod 已消失，Sandbox 已暂停，卷仍 Bound。重新登录查询仍显示关闭中、旧写入权和最近观测待确认，提示核对后端。数据库关停 `493fb4d0-604c-4e0b-b4fb-fe1eaa0d7a9e` 为 `pending_confirmation`，无确认时间。
3. `bash fence.sh <workspace>` 将原关停绑定交给[节点观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go)，实核 CRI 和 CSI 卸载。以 `workspace_member_exit.close_operation_id` 关联 `workspace_close_operation`，操作者 `b0701-operator`、成员、Workspace、原实例和卷全部匹配。关停变为 `succeeded`，页面最近观测与 `write_release_confirmed_at` 同为 07:28:29.844201。退出原 ID 返回 200、已撤权、写入权已回收、保留中。
4. 核对原 PV、claim UID 和卷句柄后仅将该临时 PV 从 Retain 切至 Delete，确认 CSI 删除保护已就绪。通过运营浏览器会话提交原申请、`workspace_and_dsh`、`retain_separately`，确认返回 201，销毁返回 202。部署模板初始移除了删除角色绑定，删除身份的权限核对返回 `no`。状态页显示已锁定销毁、退出和销毁原 ID、授权人及原因，最近观测仍为关停确认时间，在线删除、CSI、容量、备份均待确认。原 PVC/PV 仍 Bound，销毁表三项回执为空。
5. 核实独占命名空间仅本轮 PVC 后恢复[删除角色绑定](../../../deploy/kubernetes/destruction/access.yaml)，由原操作重试。CSI 对 `70b8ae19-f78f-11f1-8e18-96dc25631169` 完成 DeleteVolume，PVC、PV 和 Pod 均已消失。用原销毁 target 和 Sandbox 的销毁开始时间运行 `bash observe.sh`，由[节点观察器](../../../apps/bento-server/cmd/hostpath-destruction/main.go)核对驱动日志及目录后发布独立回执。随后撤下临时删除绑定并回读。
6. `bash run.sh OPERATOR <workspace> final <destroy>` 重查页面与两个原操作，均为 200。销毁 `15121842-5d00-4f55-b820-744dc81a9858` 在 `workspace_destruction_operation` 中的操作者、对象与页面一致。CSI 回收 07:30:05.823745324、HostPath 分配释放 07:30:15.511178658、在线删除 07:30:16.462765。页面最近观测为最后一个时间。原退出和销毁均成功，Workspace 已销毁，前三项已确认，备份独立为 `pending_confirmation`。

原始记录见该运行的 `op.log`、`req.log`、`exit.log`、`pending.log`、`fence.log`、`retained.log`、`destroy.log`、`blocked.log`、`observe.log`、`final.log` 和 `evidence/` 截图。容量依据仅为 `hostpath_allocation_released`。A04 验证处置可追溯及分项状态，备份按独立策略保留，未宣称备份删除。A03 正常取回、到期、跨账号文件与 DSH 全数据核验、生产物理容量及备份恢复演练各按所属场景验收。

## 历史范围与环境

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

3. 设置独占的连接参数并运行 [真实 Provider 浏览器入口](../../../apps/bento-server/internal/server/exit_kubernetes_browser_test.go)。使用新证据路径。关闭可选的销毁步骤。

    ```sh
    go -C apps/bento-server test -run '^TestWorkspaceExitKubernetesBrowser$' -count=1 -v ./internal/server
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

## 2026-12-11 回归边界

`TestDispositionEvidenceBrowser`、`TestWorkspaceExitBrowser` 和 `npm run check` 通过。

`TestAdmissionHTTP/WorkspaceDisposition` 的替换 Workspace 分配调用次数断言在候选与基线均失败。基线通过 Go overlay 恢复本次涉及的四个 Go 文件，用独立 PostgreSQL 库执行 `go test -race -count=5 -run '^TestAdmissionHTTP/WorkspaceDisposition$' .`，五次都记录同一替换分配键的两次 Ensure 调用。并行运行不同测试包共用一个测试库时出现一次 auth migration 冲突，串行复跑 auth 通过。

当时 A04 核准环境的实际部署拓扑、运营角色、在线删除及 CSI 回收、容量与备份留待验收。

## 历史验收记录

2026-12-10，BEN-07-01 只读查询在隔离 PostgreSQL 17 和 HTTPS 上通过 [门户与查询验收](../../../apps/bento-server/internal/server/disposition_test.go)。通过测试 OIDC 发行方登录并使用 Bento 会话，验证运营门户入口、Workspace 归属及绑定、退出待确认、写入权释放后的保留、销毁锁定、在线删除与 CSI 回收的独立状态，以及原操作按 ID 回读。无会话和已撤权会话返回 `401`，普通成员的页面与查询请求返回 `403`，授权运营查不存在的 Workspace 返回 `404`。含测试文件路径、领取人核验引用和处置原因的种子记录仅返回公开投影，缺观测时间返回 `null`，实际容量和备份继续待确认。

2026-12-10，运营查询门户接入正常退出。隔离 Chromium 通过实际 HTTPS、签名测试 OIDC 和 PostgreSQL 17 核对 Workspace 与归属成员、输入原因、取消及确认退出。普通成员无门户入口，直接访问页面或退出 API 返回 `403`；运营会话的跨站提交返回 `403`。查询失败可重新查询，提交已持久化但返回 `503` 时以原原因和幂等键重试，取得受理回执后回读同一操作。回读失败可单独重试，数据库审计核对原操作 ID、操作者、成员和原因。[浏览器验收入口](../../../apps/bento-server/internal/server/exit_browser_test.go)

2026-12-11，BEN-07-01 在 C 线独占 HTTPS、签名测试 OIDC、PostgreSQL、K3s 和 HostPath CSI 上完成联验。运营从页面提交授权退出，按原 ID 回读。节点确认原 Pod 停止且原卷卸载后，页面与 HTTP 查询展示后端确认时间和保留结果，审计关联操作者、成员、原关停及原资源。确认前的时间为空。A04 核准目标拓扑、运营角色、在线删除及 CSI 回收、容量和备份留待验收。
