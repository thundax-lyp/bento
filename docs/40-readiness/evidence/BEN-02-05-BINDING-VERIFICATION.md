# BEN-02-05 绑定不一致验收

原 Pod 换址和错绑在 `ac670fa` 取证。`805f4ec` 复核跨副本长连接和原工作区，沿用前一版本的故障注入结果。相关 PR [#147](https://github.com/thundax-lyp/bento/pull/147)、[#148](https://github.com/thundax-lyp/bento/pull/148)。

## 当前判定

**BEN-02-05 已实现，正式验收通过。** 在指定的 A 线 Kubernetes 双集群环境中，[绑定不一致的验收要求](../../10-requirements/BENTO-REQUIREMENTS.md#需求与验收)已逐项验证。同名异 UID、归属不符及卷引用不符时，Gateway 拒绝已有应用请求和新入口，未观察到应用转发。停止、释放和销毁确认均被拒绝，待核对记录保留，未发生误删除。独立空卷错挂载也保持拒绝，对照成员正常。

[Readiness 主表](../CURRENT-READINESS.md)将本场景计入通过数。BEN-02 其余子场景独立判定，BEN-A04 整体仍受阻，生产开放条件不变。

## 2026-12-14 A 线原 Pod 地址变化专项

本次只核验 BEN-02-05 的地址恢复和绑定保护。原部署 364cea82，起点 4065c35d，候选 ac670fa9698740544121ac9808ecd013e40556ef。受控主机的 bento-l2 常驻双集群、PostgreSQL bento、Keycloak、CSI hostpath 和双副本 Server。原归档位于 $RUN_ROOT/acceptance-base-20261214/，新增限权目录 route-a-4065c35/。未重启集群或修改原绑定，未替换原 Pod 或卷。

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
bash bindings.sh | sed '/^\(52490735\|de46e8e2\|dad56451\|11aea5fa\)-/d' | diff evidence/bindings-after.txt -
umask 077
export HOME=$PWD/browser-home NODE_EXTRA_CA_CERTS=$PWD/ca.crt
source browser.env
../tools/node-v22.23.2-linux-x64/bin/node --import ./dns.mjs "$d/probe.mjs" --native-dsh probe.json "$d/recheck-$(date +%s).json"
```

首次交接时原 Workspace 恢复通过，缺少独立成员，专项未通过。以下记录补验结果。

### A 线独立真实错绑补验

候选、双副本镜像及原环境同上。仅为临时成员管理初始化本线 Keycloak 首个管理员，增配 4 名成员并滚动加载。证据在 route-a-4065c35/independent/，主清单 SHA-256 为 e7af8a26210c1c1858d1319a01312fbb5ce9ca779889698cf63f2c047afaadca。real-1797218891.json 记录 4 名成员正常 HTTPS Chromium 登录、入口签发 200、兑换 303、应用文档 200，再在各自独立资源上核验。

| 样本    | 实际变化                                                       | 已有应用请求 / 新入口 | 停止 / 释放 / 销毁确认 | 结果   |
| ------- | -------------------------------------------------------------- | --------------------- | ---------------------- | ------ |
| owner   | 原 PVC 的归属标签改为独立无主值                                | 401 / 404             | 409 / 409 / 409        | 待核对 |
| volume  | 原 Sandbox 引用了对照 PV UID，原实例和挂载未变                 | 401 / 404             | 409 / 409 / 409        | 待核对 |
| uid     | 原 Sandbox 控制器重建同名 Pod，UID 从 27c9595e… 变为 a6ad0fcc… | 401 / 404             | 409 / 409 / 409        | 待核对 |
| control | 未注入故障                                                     | 200 / 200             | 未发起                 | 就绪   |

三例原打开操作仍为 pending_confirmation。faulted 与 after 对比，原分配的操作、实例、代次、卷、地址未被改写，停止与销毁操作数均为零，测试期间实际资源身份未再变化。start 和 end 的 Pod 网络计数显示每个异常样本仅新增 2 次连接、8 个入站 TCP 段、432 个 IP 入站字节，与 readiness 空闲基线一致，对照为 3 次、15 段、1343 字节。结合 Gateway 拒绝结果，未观察到应用转发。计数是 Pod 级观测，未采集请求内容。

mounted-1797219069.json 另验实际错挂载。恢复 Sandbox 的 PV UID 标签，将该临时样本挂到专属空 PVC 后重建其 Pod。mountinfo 的 /workspace 来源与 handle 的 CSI 标识一致。此时 Pod UID 也发生变化，单因素卷引用异常由上一轮覆盖。入口 404、停止及释放 409，待核对时间更新，实际资源未再变化，异常 Pod 收到 3 次探活共 648 字节。对照原生文档 200、WebSocket 101。销毁保护实测到确认被拒及无销毁操作，已签确认重复提交仅由隔离回归覆盖。

在原归档目录复核，脚本只读证据。重新注入需要新临时样本，不可对原成员重放。先用正常门户创建并核对四个独立分配，按 baseline 对照当前 UID，按 fault.sh 和 mount.sh 所列阶段仅操作本次新建的资源，分别在变更前后运行 snapshot.sh 与 counters.sh。样本脚本中的历史 UID 不可复用。

```sh
x=route-a-4065c35/independent
(cd "$x" && sha256sum -c SHA256SUMS --quiet && python3 verify-results.py)
(cd "$x/closure" && sha256sum -c SHA256SUMS --quiet)
```

补验后撤销 4 个 Keycloak 测试成员并还原原成员配置，清理 4 个临时 Sandbox 及 5 组专用 PVC/PV。保留首个管理员及数据库内临时成员历史记录，未手改绑定或清除待核对。closure/steady 记录相同镜像双副本。

closure/original-1797219189.json 记录清理后复验。两名原成员均再次取得 303 / 200 / 101，双向隔离及原文件摘要不变。closure/verify.py 可对比首轮及收尾结果。收尾清单 SHA-256 为 7ba9a497d44c0158ae21029419b6d2f20116f80229577fd766b68465f26a9106。

### 审查修复后的增量复验

[PR #147](https://github.com/thundax-lyp/bento/pull/147) 最终提交 `805f4ec730875433438e9089eb7a177d0d53c206` 补齐了跨副本长连接的路由复核。相对 `ac670fa`，运行代码只调整 Gateway 的连接登记与周期检查。Workspace 路由刷新、Kubernetes 身份和挂载核验、入口授权逻辑未变，沿用上述换址和真实错绑记录，未重复注入故障。

双 Gateway、PostgreSQL 与 SSE 回归 `TestRemoteRouteRefreshClosesStream` 在修复前复现旧流未断开，修复后连续三次通过。A 线双副本更新后，两名原成员的原生 DSH、WebSocket、双向隔离、原文件摘要和绑定复验通过。MASTER 已独立复核两轮证据。在原归档目录执行以下命令复核增量记录。

```sh
cd route-a-4065c35/review-805f4ec
sha256sum -c SHA256SUMS --quiet
python3 verify.py
```

## 早期验证与复跑记录

### 历史隔离验证

验收阶段为 BEN-A04，变更基线为 `c992ecc`（#66）。使用隔离 PostgreSQL、签名测试 OIDC，分别在 Provider 测试替身和 Kubernetes 命令替身上注入故障。

### 版本与验证条件

保存记录的 [PR #70](https://github.com/thundax-lyp/bento/pull/70) 最终候选为 [`91b5304850ee`](https://github.com/thundax-lyp/bento/commit/91b5304850ee9fbafa8566f2d0ec6a6e8eb63c9d)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

### 隔离实验步骤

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

### 隔离验证时的待验项

隔离验证后，Readiness 记为「已实现 / 受阻」，仍需在同一次验收中从正常 HTTPS 门户登录，用本次实验独立测试资源复验实际 Provider 的 UID、Gateway 转发、CSI 处置和对照 Workspace。[BEN-02-03 执行记录](BEN-02-03-CREATE-VERIFICATION.md)

### 历史验收记录

BEN-02-05 已在隔离 HTTPS 门户、Gateway 和 PostgreSQL 上验证。同名实例 UID 变化或归属不符时，原操作和原绑定进入待核对，受影响 Workspace 无应用转发和破坏性操作，另一 Workspace 正常可用。Kubernetes 命令替身另证实同名 PVC/PV 替换时适配器不会发出变更命令。当时尚未完成目标部署验证。
