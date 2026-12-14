# BEN-05-03 卷写入失败验证

双集群正式验收通过。空间耗尽、只读和写入中断分别返回 507、503、502。64 MiB 临时文件系统用于构造容量边界。相关 PR [#156](https://github.com/thundax-lyp/bento/pull/156)。

## 2026-12-14 · B 线 BEN-05-03 正式验收

### 核准范围与版本

本轮只验证 B 线原生 DSH 的 PDF 导入。保存契约是先写暂存，完整同步后发布新路径，已有路径不覆盖。每轮先对已确认的同名文件提交不同内容，再将新内容写到未发布路径。以浏览器反馈、DSH 挂载和 CSI 卷目录三方证据判定。

- 从 [765bf2a](https://github.com/thundax-lyp/bento/commit/765bf2a7715c45982cd59846b14322cd886f6c87) 归档构建。Go 1.25.3，Server 镜像 ID `sha256:3931978d2ba13631655b8fe420c975e6deb3eafc1f8aea1e4e26ee27dac71a3d`，两副本运行二进制 SHA-256 均为 `ddc9585115339f30a86dd3449ce21cf161ab51fafb3698b167b8d232d4eff1d4`。
- 受控主机独占临时双 K3s v1.34.1+k3s1，平台和沙盒 kube-system UID 分别为 `bed978c5-f4f4-4ce8-8202-40ac9bf85a52`、`48e51810-7d9f-45b3-91f9-f2783d8605f7`。PostgreSQL 17、Keycloak 26.8.2、NGINX 1.27、Agent Sandbox v1.0.10、HostPath CSI v1.17.1。Chromium 160.0.8195.19 经专用 SSH、域名限定代理和固定证书公钥访问 `https://portal.f503.test:18183`。
- DSH 0.2.2-rc.5、Node 24.19.0，测试镜像 ID `sha256:dd87959de453e563e2c2b29f9900da7082f506e44650cf60b62b82f430b7a5a4`。沿用 [#153](https://github.com/thundax-lyp/bento/pull/153) 的暂停点，须同时匹配指定样本摘要和本容器临时标记才暂停。卷满和只读轮走原写入路径。
- 写入 Pod UID `6ee96e92-0e91-46d8-9f7a-a47a59dbcdc7`，PVC UID `f2a54fa8-1633-4490-878e-24a16d338f3d`，CSI 句柄 `767108d0-f77e-11f1-88c8-ea9b58bf7f17`。第二成员 PVC UID `1e52db42-e74a-4511-87d3-a713301643a6`，句柄 `b8770969-f77e-11f1-88c8-ea9b58bf7f17`。两个 RWOP PVC 各声明 1 GiB，临时 CSI 数据目录共用独占的 64 MiB tmpfs。只验证实际文件系统写入失败，未验证每卷容量限额或持久介质故障。

### 故障和恢复

| 输入                  | 实际故障                                                                                                                | 写入结果与界面                                                                      |
| --------------------- | ----------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| full.pdf，240029 字节 | 在写入卷的 `.dsh` 下实写 66912256 字节，剩 24 个 4096 字节块。样本小于 262144 字节的单文件限制，总用量低于 1048576 字节 | 507 `workspace_storage_full`，显示「保存失败：Workspace 存储空间不足。」            |
| ro.pdf，27 字节       | 直接改挂载返回 busy。仅在目标 DSH 挂载命名空间叠加同源只读绑定，卷根和设备号不变，对照成员保持读写                      | 503 `workspace_read_only`，显示「保存失败：Workspace 为只读。请在恢复写入后重试。」 |
| retry.pdf，33 字节    | 暂存同步 7 字节后，核对 Pod、容器、未发布路径及唯一 DSH Web 子进程，终止该子进程                                        | 502，显示「未收到导入回执。可选择原始 PDF 核对版本，或重试。」                      |

写入中断时，容器 ID 前缀从 `1ff890c940dc` 变为 `9eee56e3957b`，重启计数由 0 变为 1。重进前，同一 Pod、同一卷中仍有 `.bento-pdf-7dWr4I/upload`，SHA-256 为 `a1044a1b6491e3b7fe0fae7965d2a895a5780a5b1704b6979e59c89be32ffc49`，公开路径不存在。卷满和只读两组失败后即无暂存。

三轮均从门户重进，OIDC 回调 303、访问授予 200、Gateway 兑换 303、原生 WebSocket 101。每轮同名异内容提交均返回 409 `file_exists` 并提示原文件已保留。解除故障后，新的浏览器会话核对失败目标得到 404，原文件异版本核对为 409 `version_mismatch`，原版和相邻文件均为 200。中断组在 404 后、重传前确认暂存已清空。重传、同内容再次导入和版本核对依次为 201、200、200，各轮结束时均为 `inFlight: false`。

| 文件                 |   字节 | inode | 浏览器与卷读回 SHA-256                                             |
| -------------------- | -----: | ----: | ------------------------------------------------------------------ |
| confirmed.pdf        |     34 |    49 | `bea1bbf5c8c2be49858d31f26397eba2deb56ead03ea4d2fcf0277ff625c8348` |
| neighbor.pdf         |     33 |    51 | `8f9951e564c2b413e9f6687992dafe619706e34c9fe75e364d2a4d1c3dd4804e` |
| peer.pdf（第二成员） |     29 |    67 | `28f56a2724fa6aa5eafeec146440cacc6443c46be51a7746710ca861a7b1dd2b` |
| full.pdf             | 240029 |    73 | `abf98ba6bc5d2dd99e3c38ae1c38cefa8d59ec9e44f66c5ec37f04d4b0af970b` |
| ro.pdf               |     27 |    75 | `0c113531b15a142bd40e3a706798cdde2277d1eb944d7c50cb3c716ef2d2b213` |
| retry.pdf            |     33 |    81 | `5726835b63477878dc4b02db025b985df6c99dc9fd68daa0b48f6f7ceae25ae0` |

### 结论与复核

**BEN-05-03 在上述 B 线配置通过。** 11 次卷快照中，Pod、Sandbox、PVC、PV 和 CSI 句柄的绑定保持一致。已发布文件的 inode 和摘要未变，第二成员最后重新登录核对 `peer.pdf` 返回 200。未覆盖已打开描述符的写保护、节点重启或其他存储后端。BEN-A04 和生产上线仍须独立核准。

受控主机归档位于 `$RUN_ROOT/acceptance-base-20261214/ben0503/BEN-05-03-proof.tgz`，SHA-256 为 `623038a667f4f89f5f0eb8973a5e7e60659669dd91b204f9b91ce5326e2774de`。解压后运行 `sha256sum -c SHA256SUMS` 和 `node check.mjs`，对照 `routes`、`logs/`、`stages/` 和 `restart.json`。按 `REPLAY.md` 新建独占资源，依次运行 `./cases full`、`./cases ro`、`./cases retry`、`./run control`。首次建卷时门户轮询停止，待原 Pod Ready 后重新登录进入原 Workspace，未重建卷。

临时环境 18183 已释放。常驻 18083 逐副本更新并复核双成员登录、WebSocket、原文件、隔离与运营权限。常驻两块卷的身份及四份 PDF 摘要与更新前一致。故障未注入常驻环境。

## 早期验证与复跑记录

场景归属 BEN-A04，变更基线为 `ee5a47a`，实现提交为 `54bb125`。导入先暂存并同步，再发布完整文件。同路径已存在不同内容时返回 409 并保留原文件。故障实验使用尚未发布的文件路径及已确认的对照文件。

### 版本与验证条件

[实现提交 `54bb1259b360`](https://github.com/thundax-lyp/bento/commit/54bb1259b3602a87c15c4da3283b4081db7afdec)和 [PR #59](https://github.com/thundax-lyp/bento/pull/59)可追溯。现存记录未将隔离运行绑定到精确提交或镜像摘要，实际运行 SHA 待核实。

### 实验步骤与复跑入口

在仓库根目录以可使用 Docker 的开发机运行。准备 Playwright Core 和 Chromium，将入口路径分别传入 `TEST_PLAYWRIGHT_MODULE` 和 `TEST_CHROMIUM`。运行器构建独立 DSH 镜像，启动只监听回环的临时 PostgreSQL、两个独立 DSH 写入者和测试用的 HTTPS Bento Server。签名测试发行方和 Provider 测试绑定在 Go 测试内建立。容器、镜像和临时目录都使用本次运行生成的专用前缀，运行器退出时按该前缀的已知名称回收。

```sh
node --test deploy/images/dsh/pdf-import/host.test.mjs
npm run check
node scripts/acceptance/ben-05-03.mjs "$TEST_PLAYWRIGHT_MODULE" "$TEST_CHROMIUM"
```

设置 `BENTO_PDF_FAILURE_SMOKE=1` 可仅运行单账号的门户进入、正常导入、界面版本核对和卷上校验。

### 2026-12-10 隔离实测

Google Chrome for Testing 159.0.8154.6、Docker Engine 29.9.3、PostgreSQL 17.11、DSH 0.2.2-rc.5 / Node 24.19.0。实测 DSH 镜像配置摘要为 `sha256:65b4e249f85a7996d25c0451e3137bd0c081a52923b10472567c800e160c218b`。入口依次核对 OIDC 回调 303、访问授予 200、Gateway 兑换 303 和原生 DSH WebSocket 101。

| 故障     | 实际触发                                                                        | HTTP 与界面                                               |
| -------- | ------------------------------------------------------------------------------- | --------------------------------------------------------- |
| 卷满     | 独立 8 MiB tmpfs 实占块数耗尽，逻辑 PDF 用量仍低于导入额度                      | 507 `workspace_storage_full`，提示 Workspace 存储空间不足 |
| 只读     | 原测试目录以 Docker 只读绑定挂载重新启动 DSH                                    | 503 `workspace_read_only`，提示 Workspace 为只读          |
| 保存中断 | 确认暂存内恰有已同步的 7 字节、最终路径缺失后执行 SIGKILL，再在原目录启动写入者 | Gateway 502，界面提示未收到导入回执                       |

每组都先用同路径不同内容复查 409，随后从正常门户重进，使用界面核对已确认文件（200）、同路径异内容（409）、失败目标（404）和第二成员的版本（200）。另通过 Docker 进程直接读取文件系统，比较两个成员的已保存 PDF SHA-256、检查目标文件和暂存不存在；解除故障后，重新导入返回 201，卷上校验值匹配。第二成员保留单独挂载和独立浏览器会话。
