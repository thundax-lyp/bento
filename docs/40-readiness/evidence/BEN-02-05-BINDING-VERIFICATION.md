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

## 2026-12-14 A 线原 Pod 地址变化专项

本次只核验 BEN-02-05 的地址恢复和绑定保护。原部署 364cea82，起点 4065c35d，候选 ac670fa9698740544121ac9808ecd013e40556ef。server-007 的 bento-l2 常驻双集群、PostgreSQL bento、Keycloak、CSI hostpath 和双副本 Server。原归档位于 ~/bento-dev/bento-l2/acceptance-base-20261214/，新增限权目录 route-a-4065c35/。未重启集群或修改原绑定，未替换原 Pod 或卷。

| 原 Workspace                         | 地址变化（10.244.152） | HTTPS 入口 / 文档 / WS | 原 PDF 字节数及 SHA-256                                                |
| ------------------------------------ | ---------------------- | ---------------------- | ---------------------------------------------------------------------- |
| 9ccc6953-78fc-4e0c-8806-e85a7adb2da6 | .10 → .17              | 303 / 200 / 101        | 354 / 7743eb625293a70b451a711877d511f20e45edd916d9446bbf52633b53c153fc |
| 1b4d7c97-459f-4c89-b431-1c38814da608 | .11 → .18              | 303 / 200 / 101        | 354 / 367625223cf0467b21e6be2c96bcfc312be4a0346360a1c943ba530ed99e894c |

- 事前 manifest 覆盖 live.txt、bindings、bento.dump、toc 和原清单副本。备份经 pg_restore -l 检查目录，未试恢复。rollback 为旧镜像 ID。候选 git archive 与两端摘要一致，steady 记录两副本均就绪，镜像 ID 为 sha256:3a2359135847c762f1075e04ef16507cc66928c580b20157144ac04fde2e29ff。
- test-1797218234.json 记录正常 Chromium 登录和 DSH 原生读取。两方向跨成员门户均返回 404，环境域均返回 401。post-browser.txt 与 live.txt 前两行前四列一致，含 Workspace、PVC/PV、实例 UID 和代次，待核对时间已清空。卷内独立摘要与 DSH 读回均一致。
- negative.log 记录上述隔离负例回归，race.log、check.log 和 concurrent.log 分别记录包级竞态检查、仓库检查和三次扩展路由测试。扩展测试基于候选补充，覆盖只读挂载、成员撤权及并发提交。替身结果只计回归。

在 A 线原归档目录复核与重跑正常访问。脚本只读取指定原文件，重跑无法再现已恢复的历史待核对状态。不要重放初建或故障脚本。

```sh
sha256sum -c SHA256SUMS --quiet
d=route-a-4065c35
(cd "$d" && sha256sum -c manifest && sha256sum -c SHA256SUMS)
bash bindings.sh | diff evidence/bindings-after.txt -
umask 077
export HOME=$PWD/browser-home NODE_EXTRA_CA_CERTS=$PWD/ca.crt
source browser.env
../tools/node-v22.23.2-linux-x64/bin/node --import ./dns.mjs "$d/probe.mjs" --native-dsh probe.json "$d/recheck-$(date +%s).json"
```

专项正式验收未通过。原 Workspace 恢复通过，独立真实错绑负例待验证。整项 A04 和生产核准保持原结论。
