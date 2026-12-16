# BEN-05-07 · 原生导入中断与回执丢失

## 2026-12-16 · A04 应用验收通过

按[需求](../../10-requirements/BENTO-REQUIREMENTS.md)验证 Gateway 行为。沿用[原生文件实测](BEN-05-05-NATIVE-DSH-FILES-VERIFICATION.md)的票据入口、session/create 与 uploadFileBinary。旧 PDF 结果只作历史记录。

server-007 L3 的原门户只有 dev 账号，五个容器保持停止。使用两名合成成员、内存授权、固定绑定和同一 Gateway，分别经 8766、8767 进入独立 DSH。两个容器共享隔离网络，各有 64 MiB tmpfs 工作卷。Gateway 从 312e5eb9286017bc6abada06e36ae7f358f4886e 的 internal/gateway 用 Go test overlay 加载归档 check.go 编译。与 ef664e1656cbe2731028e549d2271370e7dabfdb 对比，docs 以外无变化。使用 bento-l3-dsh:ef664e1，镜像 ID 为 105289dddea825c12c9a1c64556373527be0e7987e92cf7bb083f7c78b48221f。

按成员、唯一文件名和请求序号关联 final.log 的 start、Gateway down 与转发点 up。每次发送 524288 字节。转发点在首次故障窗口内等 Bob 完成才断开，显式重试前检查活动请求和附件。

| 首次请求 | Gateway 入口 / 上游 | 断开位置及卷结果                                      | Alice / Bob        | 释放                |
| -------- | ------------------- | ----------------------------------------------------- | ------------------ | ------------------- |
| cut.bin  | 1 / 1               | 向 DSH 写出 4096 字节后断开，目标摘要目录不存在       | 502 / bob1.bin 200 | 703 ms 后活动请求 0 |
| lost.bin | 1 / 1               | 收到 DSH 200 并逐字节读回后丢弃回执，断开后文件仍完整 | 502 / bob2.bin 200 | 701 ms 后活动请求 0 |

两次均未伪报成功。Bob 每次入口、上游各一次。Alice 各显式重试一次后各累计 2 / 2，均返回 200。原生附件摘要前缀分别为 33a150bceb13 和 228c5bf3f9b0，与卷内容一致。两卷末次清单各有本成员两个文件及对应对象。Gateway connections 最终归零。计数针对代理到 DSH 的 HTTP 请求，DSH 内部文件重试不计入代理重放。

### 复跑

在 B 线取得资源窗口后执行。先核对镜像 ID，保留原始记录。首次调试对重试再次注入故障，随后遇到压缩回执解析错误，最终仅首次注入并请求 identity 编码。只采信 final.log。

```sh
cd ~/bento-dev/bento-l3/dev-ef664e1/e2e/evidence/BEN-05-07/l3-20261216-1458
sha256sum -c SHA256SUMS
docker image inspect bento-l3-dsh:ef664e1 -f '{{.Id}}'
bash run.sh > "replay-$(date +%s).log" 2>&1
docker ps -a --filter name=bento-l3-507
```

归档五项校验通过，清理后无本轮容器。复跑须核对 PASS、两组上下游次数、状态和分卷清单。Node 客户端直接访问真实接口，未验证浏览器提示、PostgreSQL 配额槽、生产身份切换、CSI 持久性或负载指标。

## 历史 PDF 路径

三类故障均返回 502，落盘结果不同。按重入前后的文件清单区分未发布、临时残留和已发布但回执丢失。相关 PR [#153](https://github.com/thundax-lyp/bento/pull/153)。

## 2026-12-14 · B 线 BEN-05-07 正式验收

**正式验收是否通过：是。** 本次核准范围仅为 BEN-05-07。三组均经正常门户重新登录、按所选原始文件核对版本并重试。下文结果更新本页早期记录中该子场景的受阻结论。BEN-A04 整体及生产上线条件仍须单独核对。

### 版本和环境

常驻入口 18083 的两个 Server 仍为 `364cea8`。#147 调整了路由和长连接复核，本次另建 B 线独占环境，使用 `f2a8ceb6ad9b4e3ac039156ea6020bc3bd01f71a` 重新构建并完整复跑。未沿用旧版 Docker 卷、受控 EIO 或整 Pod 重建结果。此前进程中断预执行提供了仅匹配合成样本和容器标记的暂停夹具。

- K3s v1.34.1+k3s1 平台、沙盒的 kube-system UID 分别为 `d9433065-4def-46ed-8f94-bd144a913678`、`572a9f02-6d49-4a84-afbe-24623b90de0c`。平台单节点双 Server 副本，实际镜像 ID 均为 `sha256:3931978d2ba13631655b8fe420c975e6deb3eafc1f8aea1e4e26ee27dac71a3d`。独占 PostgreSQL 17、Keycloak 26.8.2 测试 realm、Nginx HTTPS 18183 和临时成员。Chromium 160.0.8195.19 经 SSH 转发并固定测试证书公钥。
- Agent Sandbox v1.0.10、HostPath CSI v1.17.1、原生 DSH 0.2.2-rc.5、Node.js 24.19.0。基础镜像 ID 为 `sha256:c8be2864497633a8e96f56f1da4200bfffd2698652c0c8726e095bef0bdf8f6d`，加入写入暂停点后 Pod 实际镜像 ID 为 `sha256:dd87959de453e563e2c2b29f9900da7082f506e44650cf60b62b82f430b7a5a4`。
- 唯一新成员的 Workspace 为 `b6828ca5-d181-4a97-860d-a56d5af28736`。Pod UID `35fc3598-3396-46a6-8fef-2c7210444a8f`、RWOP PVC UID `90524a71-7eac-4ce7-85ba-bda3d8a1dccb` 和 PV UID `bffec1da-d9d5-4406-861b-736716b5442c` 全程不变。

### 故障、重进和重试

原生控件先导入 `old.pdf`，返回 201。每组分别用新浏览器上下文触发故障、核对和重试。含基线在内的 10 次有效进入均记录 OIDC 回调 303、授权 200、票据兑换 303 和 WebSocket 101。三次中断均返回 502，页面提示未收到导入回执。仅传输和回执两次指定 POST 经故障代理，后续核对与重试走正常入口。

| 顺序与目标          | 中断点及卷上状态                                                       | 重新进入核对    | 同内容连续重试       | 逻辑用量（故障前 → 故障后 → 重试后） |
| ------------------- | ---------------------------------------------------------------------- | --------------- | -------------------- | ------------------------------------ |
| 传输 · transfer.pdf | 33 字节仅向上游转发 7 字节后断开，目标不存在，暂存 0                   | 404             | 201、200             | 28 → 28 → 61 字节                    |
| 回执 · receipt.pdf  | 已收到上游 201 和完整摘要，丢弃响应；卷上已有 32 字节，inode 275000678 | 200，匹配原回执 | 200、200，inode 不变 | 61 → 93 → 93 字节                    |
| 写入 · retry.pdf    | 同步前 7 字节暂存后停止 DSH Web 写入进程，公开路径不存在               | 404，暂存清零   | 201、200             | 93 → 93 → 126 字节                   |

写入组复查指定 Pod、容器 ID、DSH 子进程及临时标记后触发。容器 ID 前缀由 `68442233a793` 变为 `3681735e691c`，重启计数从 0 到 1。新容器首次核对前仍可读到 `.bento-pdf-3v8nJm/upload`，7 字节 SHA-256 为 `a1044a1b6491e3b7fe0fae7965d2a895a5780a5b1704b6979e59c89be32ffc49`。重进核对后卷清单与中断前一致。未改变 Pod 绑定。

每组将本轮内容改用旧文件名，核对返回 409 `version_mismatch`，导入返回 409 `file_exists`，原版本仍可查到 200。重试后又以旧内容对准本组新文件名，得到相同两项冲突。逐次从挂载卷读取字节计算摘要，比较原件 inode 和文件清单。按扩展的逻辑计量排除顶层 `.dsh` 和暂存目录，单文件上限 262144 字节、总量上限 1048576 字节。每组核对及重试结束均为 `inFlight: false`、暂存 0。最终仅以下 4 个计量文件。

| /workspace 下文件 | 字节 |     inode | 浏览器版本与卷读回 SHA-256                                         |
| ----------------- | ---: | --------: | ------------------------------------------------------------------ |
| old.pdf           |   28 | 275000624 | `1aaf86d6e846a803b9286f0cb774cb27aff08ea8c42c121d8503252f502c96de` |
| transfer.pdf      |   33 | 275000676 | `1d8d4cce94450ae7d946bdae85e9d51f2f88b2b01a134c3b32e1192a41d42875` |
| receipt.pdf       |   32 | 275000678 | `54964eee337385ee5d4a264d03762a58d609ed71be8aa9d1fe3b1e9be38704c8` |
| retry.pdf         |   33 | 275000675 | `5726835b63477878dc4b02db025b985df6c99dc9fd68daa0b48f6f7ceae25ae0` |

### 复跑与边界

受控主机的 `bento-l3/evidence/ben-05-07-f2a8ceb/` 保留 81 项原件，`SHA256SUMS` 自身摘要为 `e0ea702bdc489039f664f32a003a6a026d7341baceb16fef215267b598d4cdbf`。执行 `sha256sum -c SHA256SUMS` 和 `node check.mjs` 可复查文件、计量、暂存及绑定。按 `REPLAY.md` 重建独占环境并替换本轮标识，先执行 `bash run old fault-transfer verify-transfer save-transfer fault-receipt verify-receipt save-receipt`，再配合 `node driver.mjs fault-retry` 记录暂停与容器替换，最后执行 `bash run verify-retry save-retry`。用 `relay.jsonl`、`routes`、浏览器日志及各阶段卷快照交叉核对。

首次建卷时 CSI 镜像尚在导入，浏览器等待超时。CSI 4/4、卷 Bound 后沿同一操作继续进入并建立基线。双副本启动期间 PostgreSQL 曾报告死锁，写入组重进另有一次 `/api/credentials/describe` 502，均未阻断上述 PDF 操作。本次未验收部署稳定性、跨节点高可用或其他后端。取证后已清理临时容器、卷、网络、镜像别名和隧道，18183 释放。常驻 18083 仍监听，两个原副本 Ready、两块原卷 Bound。

## 早期验证与复跑记录

2026-12-10，三个故障场景和门户冒烟验证通过。Chromium 158.0.8127.18 经隔离 HTTPS 故障注入代理访问原生 DSH 0.2.2-rc.5。另用只读容器独立检查本次实验 Docker 挂载卷。

### 版本与验证条件

DSH 扩展实验的 Bento 基线与扩展提交见下文。门户冒烟运行的 Server 构建来源在现存记录中未单独核实。

### 实验步骤

1. 从 HTTPS 代理进入原生 DSH，选择已知内容的 PDF。第一轮只转发前 7 字节后断开。
2. 第二轮在写入者同步 7 字节暂存后终止 DSH。分别重新进入环境，通过界面核对所选版本，从独立只读容器查看目标路径和暂存，再以同一内容重传。
3. 第三轮在写入成功后拦截 201 回执。重新进入后核对原件摘要，再用同名异内容和同内容分别查找或重传，验证原 inode 与暂存状态。

### 实测结果

| 注入点                            | 中断后                                 | 重新进入并重试                                                                                                           |
| --------------------------------- | -------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| 上游只收到 7 字节                 | 代理返回 502，界面显示未收到导入回执。 | 查找返回 404，原路径无文件，暂存为 0，重传返回 201。                                                                     |
| 已写入并同步 7 字节暂存时终止 DSH | 代理返回 502，界面显示未收到导入回执。 | 查找返回 404，原路径无文件，暂存为 0，重传返回 201。                                                                     |
| 保存成功后丢弃上游 201 回执       | 代理返回 502，界面显示未收到导入回执。 | 查找返回 200 并匹配原 SHA-256，同名异内容的查找及导入均返回 409。相同内容重传返回 200，inode 保持为 61546968，暂存为 0。 |

| 实测保存路径            | 字节 | SHA-256                                                            |
| ----------------------- | ---- | ------------------------------------------------------------------ |
| /workspace/transfer.pdf | 35   | `5b3af5d912aa507dba2bc528df8eaafbb6018c485b5476fd3cf592d856e89a55` |
| /workspace/volume.pdf   | 34   | `de15311258a3125f400f224ce6d0cee555191e7458337e71bf0435a06758105a` |
| /workspace/receipt.pdf  | 34   | `a026038a4ebdbd0a629596256f672c8fdabb0cc5ca68ad25cb2928ad40e8c3c5` |

另用签名测试 OIDC、隔离 PostgreSQL 和预置 Provider 绑定验证门户入口。每次使用新浏览器上下文，OIDC 回调、入口授权、票据兑换和原生 WebSocket 分别返回 303、200、303、101。普通导入返回 201，第二次导入的 201 回执被丢弃。重进后两个 PDF 都能查询并经界面及卷读回确认 SHA-256，暂存为 0。核准目标 OIDC、入口、CSI 和沙盒分配或替换仍待取证。

- 主干基线 · `3c4ca0e9dd2864ad55b54a29fbf5a23f95b83b29`
- 扩展提交 · `0d35b03776e1630ab61233806f33a7e03bbed566`
- Node.js · `24.19.0`
- 镜像配置摘要 · `sha256:3a780c00f3850ff61fcae9c17f1a3640f590e613e0b6f61b6bc4fd78af20b8a1`

### 追溯

来源为 [PR #55](https://github.com/thundax-lyp/bento/pull/55) 的验收记录，正文保留本次复核所需的观测。

### 回归与核准目标复验

`node --test deploy/images/dsh/pdf-import/host.test.mjs` 在独立临时目录复现了传输以有效 PDF 前缀提前结束、流式传输报错、暂存写入 7 字节后子进程被 SIGKILL、以及保存成功后丢弃回执。重开后核对 404 或匹配的版本、原文件内容、inode 和暂存清理。 [故障回归测试](../../../deploy/images/dsh/pdf-import/host.test.mjs)

核准目标的 A04 验收从 HTTPS 门户登录原生 DSH Web，在专用测试卷上分别中断上传连接、在暂存写入期间终止写入者、拦下成功响应。每次重开后通过「核对 PDF 版本」选择原始 PDF，记录界面状态、文件路径、卷上 SHA-256 和暂存目录列表，再重试同一个文件。第三组另用同名不同内容的 PDF 核对 409 和原文件校验值。最终核对未完成文件不可见、成功重试保留同一原件、临时数据清空。核准目标的三组浏览器与卷联合验收仍待完成。

### 本机双 K3s 回执丢失联验

[PR #125 的本机证据](BEN-05-06-PDF-IMPORT-LIMITS-VERIFICATION.md#本机双-k3s-上传中断与安全重试)覆盖发送 64 字节后断开并安全重试。本轮验证的故障点是文件已发布、浏览器尚未收到成功回执。任务基线为 `3883ff3432836b90e0f0aa58fede650941ac5fc2`。本线部署镜像的构建基线为 `9f684b3bc237789a915022e40901db8ddb9e5046`，两提交之间的差异仅为 #125 的验收文档。

故障注入限定为原生「导入 PDF」发出的一个匹配文件名和 SHA-256 的 POST。夹具使用此浏览器会话和环境 Origin，经 B 线回环 HTTPS 入口转发完整请求，读取实际 Bento Gateway 返回的 201 后丢弃回执，并让原浏览器请求收到连接重置。回查和重试均由原生 DSH 控件发起，卷盘点从实际写入 Pod 的挂载执行。

2026-12-12 13:54（北京时间），Chromium 158.0.8127.108 从回环 HTTPS 门户经 Keycloak 26.8.2 登录，经 NGINX 和 Bento Gateway 进入 DSH 0.2.2-rc.5（Node.js 24.19.0）。Server 镜像 ID 为 `sha256:ac60a3f399d1d9eb6b5bf1f61cedf6e1f0731b724cb3c70c97c2ebd71c2678cf`，DSH 镜像 ID 为 `sha256:190ed1fcfcded52895877dc01024d9cc9c30a247946e0b74bac0354b5b2a29ec`。Workspace `7ad00f18-db67-4e27-bfe0-372fe49fb952` 使用 HostPath CSI 1 GiB RWOP 卷，Pod、PVC、PV UID 分别为 `61b1c033-20bc-4b7b-a85b-06fa7a9bf256`、`8bf7d765-379b-4703-bba7-ec6b89b828dc`、`e857ec53-0443-40f5-a2a9-25cdb7919f3f`。导入限制为单文件 262144 字节、Workspace 1048576 字节、同时 1 笔。

- **回执丢失。** Gateway 返回 201，浏览器收到 `net::ERR_CONNECTION_RESET`，界面提示未收到导入回执。卷中只新增 `/workspace/ben-05-07-f20a3953-07f7-4293-b8fa-5561ea2a7d47.pdf`，385 字节，inode `1050227`，SHA-256 为 `a45777ace64344a857ccd42318f52eeabca09a9d01ab1f2a695444a301d45f2c`。
- **重新进入和重试。** 关闭原浏览器上下文，重新登录并打开同一 Workspace。「核对 PDF 版本」返回 200，路径、大小和摘要与被丢弃的回执一致。原生 DSH 会话读回文件字节并验证了同一 SHA-256。「导入 PDF」重选同名同内容返回 200，回执及卷上 inode 保持一致。
- **重名与卷终态。** 将待导入内容对准一个已有旧 PDF 的文件名，核对返回 409 `version_mismatch`，导入返回 409 `file_exists`，原件 inode、大小和 SHA-256 保持。按扩展的逻辑配额口径，用户文件从 2 个增为 3 个，用量从 674 增为 1059 字节。重试后文件清单与 201 后盘点相同，导入暂存为 0，`inFlight: false`。取证后移除本轮新增 PDF，用户文件盘点恢复到测试前状态。

复跑夹具 `ben-05-07-receipt.mjs` 和原始结果 `evidence/ben-05-07-receipt.json` 保存在 B 线运行目录。字节读回复用[原生 DSH 会话夹具](../../../scripts/acceptance/ben-a02-lifecycle.mjs)。`node --test deploy/images/dsh/pdf-import/host.test.mjs` 通过 14 项。核准目标的组织 OIDC、实际入口与 CSI 仍需复跑传输中断、写入中断和成功回执丢失三组。本机回执丢失联验通过，BEN-A04 的 BEN-05-07 仍为「已实现／受阻」。

### 本机双 K3s 写入阶段中断联验

2026-12-12 14:06（北京时间），B 线在上节同一门户、Keycloak、Bento Gateway、DSH 版本和 HostPath CSI RWOP 卷上补测。Server 仍为 `9f684b3bc237789a915022e40901db8ddb9e5046` 的镜像。DSH 夹具镜像从同一归档的镜像索引 `sha256:031c006a6cdf634e9939ebe5efcf26b3b201f31e07769abcae06bfc74d06274d` 派生，Pod 实际镜像 ID 为 `sha256:036db9ba0e9de134ee5ab089d6ebf608f851930884a226d5e21605b279318c3a`，Pod UID 为 `41ec0e73-abd8-4275-8a3e-de12828e48df`。Workspace、PVC 和 PV UID 与上节一致。

- **写入触发点。** 浏览器经原生控件发出完整的 383 字节 PDF。夹具只启用本轮合成文件的 SHA-256，在暂存文件的 `writeFile` 内先写入前 7 字节并同步，随后等待观测。通过实际写入 Pod 的卷挂载读到 `/workspace/.bento-pdf-YMJjYb/upload` 的 7 字节前缀，SHA-256 为 `a1044a1b6491e3b7fe0fae7965d2a895a5780a5b1704b6979e59c89be32ffc49`。此时 `inFlight: true`，目标文件尚未发布。
- **中断与回收。** 让该次暂存写入返回 `EIO`。Gateway 返回 503 `workspace_save_failed`，原生界面显示保存失败。随后 `inFlight: false`，暂存为 0，卷用户文件清单仍为 2 个文件、674 字节。旧 PDF 的大小、inode 和 SHA-256 保持。关闭原浏览器上下文并重新登录，目标版本核对返回 404。
- **安全重试。** 重试返回 201，发布 `/workspace/ben-05-07-write-661ab98a-0501-4d4d-8976-5267d03b2de3.pdf`，383 字节，SHA-256 为 `ad7310591f7c4ea540c13346436defc13f824a56600d6bf373de480a502553c0`。原生 DSH 会话读回相同字节。同内容再次上传返回 200，inode `1308898` 保持，用户文件维持 3 个、1057 字节，暂存为 0。同名异内容核对及导入均返回 409，旧 PDF 保持。取证后删除本轮新增文件，盘点恢复到试验前。

B 线私有运行目录保留复跑入口 `ben-05-07-write-run.mjs`、浏览器夹具 `ben-05-07-write.mjs`、写入钩子 `ben-05-07-write-fault.mjs` 和原始结果 `evidence/ben-05-07-write.1797055517052.json`。MASTER 发放时段后，以 `node ben-05-07-write-run.mjs --master-window-granted <当前聊天 ID>` 复跑。运行结束恢复 B 线原镜像别名、正常停机并释放本线锁。写入错误只作用于匹配摘要的一次暂存操作，DSH 写入进程继续运行。核准目标的三组浏览器与卷联合验收仍待完成，写入者进程被终止后的恢复沿用上文隔离证据。
