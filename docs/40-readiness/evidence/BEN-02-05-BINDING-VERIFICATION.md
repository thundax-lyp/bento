# BEN-02-05 绑定不一致验收

验收阶段为 BEN-A04，变更基线为 `c992ecc`（#66）。使用隔离 PostgreSQL、签名测试 OIDC，分别在 Provider 测试替身和 Kubernetes 命令替身上注入故障。

## 版本与验证条件

保存记录的 [PR #70](https://github.com/thundax-lyp/bento/pull/70) 最终候选为 [`91b5304850ee`](https://github.com/thundax-lyp/bento/commit/91b5304850ee9fbafa8566f2d0ec6a6e8eb63c9d)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 隔离实验步骤

为 `BENTO_AUTH_TEST_DATABASE_URL` 和 `BENTO_WORKSPACE_TEST_DATABASE_URL` 提供专用本地 PostgreSQL 管理库连接。测试创建并删除独立数据库，通过正常登录、门户 API、Gateway 应用入口和运营 API 回读结果。

```sh
go -C apps/bento-server test -race -count=1 -run '^TestPortalBindingMismatch$' -v ./internal/server
go -C apps/bento-server test -count=1 -run '^TestKubernetesBindingMismatchLeavesSameNameClaimUntouched$' -v ./internal/environment
go -C apps/bento-server test -race -count=1 -run '^TestAdvanceCloseUsesOriginalBinding$' -v ./internal/workspace
npm run check
```

| 路径                                                                                        | 观测结果                                                                                                                                    |
| ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| 同名实例 UID 变化（应用尚未就绪）、Provider 返回另一成员的分配、Provider 判定后端所有者不符 | 旧票据、已有应用会话请求和新授权均被拒绝，应用转发计数无变化。摘要和原打开操作明确待核对，运营查询仍返回原成员、原实例、原卷和绑定版本。    |
| 停止、释放、销毁确认及使用已有确认申请销毁                                                  | 请求冲突，Provider 停止、销毁准备和删除调用计数为零。                                                                                       |
| 原绑定重新就绪、对照成员继续访问                                                            | 恢复同一个打开操作和原应用内容。另一 Workspace 的既有会话和原应用内容始终可用。                                                             |
| 原卷的名称被其他归属或不同 UID 的 PVC/PV 占用                                               | Kubernetes Provider 识别归属异常或拒绝原停止目标，销毁适配器拒绝固定或删除替换卷。替身记录的命令均为读操作，同名替换卷的 fixture 内容未变。 |

对于已受理的关停，队列先提交原写入绑定核对，再在后续尝试调用停止。回归验证停止回执丢失且原写入实例已不可见时，原关停操作仍可继续对账。

## A04 余项

Readiness 为「已实现 / 受阻」。核准目标仍需在同一次验收中从正常 HTTPS 门户登录，用本次实验独立测试资源复验实际 Provider 的 UID、Gateway 转发、CSI 处置和对照 Workspace。[BEN-02-03 执行记录](BEN-02-03-CREATE-VERIFICATION.md)

## 历史验收记录

BEN-02-05 已在隔离 HTTPS 门户、Gateway 和 PostgreSQL 上验证。同名实例 UID 变化或归属不符时，原操作和原绑定进入待核对，受影响 Workspace 无应用转发和破坏性操作，另一 Workspace 正常可用。Kubernetes 命令替身另证实同名 PVC/PV 替换时适配器不会发出变更命令。A04 核准目标部署待完整验收。
