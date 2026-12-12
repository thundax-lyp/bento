# BEN-08 本地双 Provider 开发验收

2026-12-12 在 Worker C 的独立 Bento checkout 执行。实现提交为 `fb3625d`，随后合入 `origin/main` 的候选为 `81bfd8b`。测试使用本地 Docker、隔离 PostgreSQL、Chromium、签名测试 OIDC 发行者和实际 DSH 0.2.2-rc.5。E2B 使用本机 Embed API 0.32.0 和 SDK 2.67.1。OpenShell 使用本机 Docker Gateway 和 CLI 0.1.6。

部署与复跑见 [本地 Provider RUNBOOK](../../../deploy/local-providers/RUNBOOK.md)。最后一轮顺序运行 OpenShell 与 Embed，两个 `TestLocalProviderPortalReleaseReopen` 均通过。运行器给控制面和应用连接建立本任务专用的回环转发。凭据由本机开发环境注入。

## BEN-08-01 分配、授权、释放及重开

浏览器登录 Bento 并打开未分配的 Workspace，从实际 DSH 写入 PDF、创建会话并修改标题。在门户点击释放，轮询原操作直到成功。原应用访问返回 `401`。重开后，门户入口兑换返回 `303`，应用使用原 Workspace 下的新运行实例。数据库核对同一成员、原分配键和存储绑定，实例 ID 与版本均变更。浏览器通过实际 DSH API 读取原会话标题，并通过 DSH Workspace 文件接口读取原 PDF 字节并核对 SHA-256。

| 后端      | Workspace                              | 原实例 → 新实例                                                                 | 保留的存储绑定                         | 读回的 DSH 会话                                |
| --------- | -------------------------------------- | ------------------------------------------------------------------------------- | -------------------------------------- | ---------------------------------------------- |
| E2B Embed | `843d2e3d-6f72-41e8-b907-e6885adb7a55` | `iva0opoiyam7z42r45jc6` → `igzmkhfnt0r08xt8d23i1`                               | `c6e13480-c59b-4c3b-ad30-0ae42e600d20` | `session-710c811e-0514-49b6-9e82-6380a64c472c` |
| OpenShell | `44f73060-8141-4985-896d-d5f1076c9ab5` | `d86d660d-a961-4243-8018-42acfe71630b` → `4af99854-fef9-4299-8ec6-924d021b03a3` | `188e5a33-67f4-4963-a7c9-ad45339a7616` | `session-8f7aabfe-8b1a-4747-9ffa-766b9541ef9f` |

两端的 PDF SHA-256 均为 `264d97cec48615ec4289b5e17b59ba493bada218b0e98be0d47195ee516a6f36`。E2B 释放前停止专用 DSH 用户的进程，确认归档落盘并销毁原沙盒。新沙盒恢复前校验归档，其 SHA-256 为 `560779174cb9398a4fcd58d5280be124ad48f956553f6a8bc07a197597ea6b3c`。归档位于 Worker C 的 `../e2b-workspace/data`。OpenShell 停止原计算，保留 Gateway 沙盒登记与原 Workspace，重开时核对存储标识及新的运行代次。

E2B Embed 基础计算冒烟通过。该发行版的原生 `Volume.create` 返回 `501`，本地验收采用独立归档存储。 [E2B Embed 支持范围](https://e2b.dev/resources/introducing-e2b-embed)

## BEN-08-02 能力声明与拒绝

两端均声明支持释放。浏览器看到停止操作限制，直接通过同一 Bento HTTP 入口提交停止返回 `409 provider_operation_unsupported`。摘要和授权入口在拒绝前后相同。结束时数据库只有一个合法的释放操作，原实例与原写入绑定一路保持到受理释放。另一已登录成员直接请求该 Workspace 的释放返回 `404`，未获得应用访问。

## BEN-08-03 连接故障、原绑定和未知结果

- 对 E2B 切断本次桥接的应用代理连接，对 OpenShell 切断本次桥接的 Gateway 连接。Bento 门户显示环境后端暂不可用，原成员访问返回 `502`，另一成员仍返回 `401`。恢复后原成员重新经门户换票并读回原 DSH 会话，Workspace 与应用地址不变。
- E2B 管理 API 成功创建首个沙盒后丢弃响应。重试通过原分配和代次的元数据找到该实例。整个流程只观察到两次创建请求，分别对应首次分配和受控释放后的重开。
- 两端在后端确认释放后各丢弃第一次 Bento 释放确认。Worker 使用原目标重试，门户用同一幂等键重投取得同一操作 ID，数据库只保留一条释放记录。只有新的运行实例经过原存储绑定核对后才发布入口。

本记录覆盖开发环境的受控生命周期及上述故障。E2B 实例意外丢失后无归档的恢复、运行中任务或原进程恢复、主机和归档介质故障，以及 OpenShell 删除沙盒后的外置数据挂载、Gateway 状态库生产切换仍需单独验收。BEN-P04 保持受阻。
