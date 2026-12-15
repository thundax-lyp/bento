# BEN-05 与 BEN-12 原生 DSH 文件传输

2026-12-15，MASTER 本地隔离验证。用户指定与 DSH 一致，默认不限文件类型，本轮不接 S3。原生会话上传和已有文件下载的下列断言通过。BEN-A02 与 BEN-12 整体验收受阻。

## 构建与复跑

基线 `75587bc3b9f2cf5fd9c727ae36964c67b10a483e` 加本地改动。运行代码清单 `code-final.sha256` 的 SHA-256 为 `405c4b7297f5a7df5dafc0b5aa6bbdeb7f6fdf8b0a98b0943befb1ce08b2e357`。本机 Docker arm64 镜像 ID 为 `sha256:b8f59fdd1eb31a62518cbab6426c88c9d625df16d95d5ad7a6a1f63415f5e855`，容器内核实 DSH 0.2.2-rc.5。只设置工作目录，不加载 PDF 扩展或整读补丁。

使用独立空 PostgreSQL 17.12、两个 Bento HTTPS 测试副本、一个 DSH 容器与一次性卷。OIDC、模型和 Provider 使用夹具，预置 Ready Workspace。Chromium 信任测试证书例外，握手日志可见自签证书拒绝。未执行生产身份、Kubernetes 生命周期、资源压力或 E2B 内存复测。

1. 从仓库根目录执行 `docker build -t bento-native-75587bc:verify deploy/images/dsh`。将 `BENTO_TEST_DSH_IMAGE` 设为上述标签，`BENTO_AUTH_TEST_DATABASE_URL` 指向专属测试数据库，`BENTO_TEST_PLAYWRIGHT_MODULE` 指向已安装 Chromium 的 Playwright 入口。
2. 执行 `go -C apps/bento-server test ./internal/server -run '^TestReadyWorkspaceNativeDSHBrowser$' -v -count=1`，确认用例未跳过。[Go 夹具](../../../apps/bento-server/internal/server/native_dsh_browser_test.go)核对后端回执与重挂，[浏览器断言](../../../scripts/acceptance/native-workspace-files.mjs)核对原生操作及字节。
3. 用例结束清理专用容器及卷，移除本轮临时数据库与测试镜像，保留日志。

## 断言和实测

| 操作                                               | 预期                                       | 实测                                                                                                                                                |
| -------------------------------------------------- | ------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| 登录并进入同一 Workspace                           | HTTP 与 WebSocket 可跨副本使用，能完成对话 | 303、200、101，副本 0 与 1，收到助手回复                                                                                                            |
| 从会话添加 report.pdf、notes.txt、data.bin、README | 不按类型拦截，回执与内容一致               | 15、19、4、13 字节全部通过，PDF 为格式标记样本，未验证解析                                                                                          |
| 添加 large.bin                                     | 独立检查上传能否超过下载边界               | 33554433 字节通过，原生附件回执 ID 非空、文件名、字节数、SHA-256 一致，未测上传上限                                                                 |
| 右键下载四个同名已有文件                           | 下载原文件，内容与附件独立                 | 均与预置的 `native-download:<文件名>` 字节一致。README 建议保存为 README.txt，卷上名称不变                                                          |
| 下载全零文件                                       | 32 MiB 成功，多 1 字节明确失败             | 33554432 字节 SHA-256 为 `83ee47245398adee79bd9c0a8bc57b821e92aba10f5f9ade8a5d1fae4d8c4302`。超限 RPC HTTP 200，界面提示 Could not save，未触发下载 |
| 停止容器并另起只读容器挂原卷                       | 附件可读且无静默覆盖                       | 五个附件摘要一致，卷根四个原文件不变，无 large.bin。不能据此认定已另存到用户路径或从门户重开成功                                                    |

原件在 `/tmp/bento-master-native-75587bc/`。前期修正测试域名与路由、工作目录选择、后台响应体读取与压缩解码、浏览器建议文件名断言及夹具编译问题。保留探索日志，最终以 `browser-17.log` 为准，11.76 秒通过，含各文件摘要，日志 SHA-256 为 `6147b1afe2ff0e468611161f66729bcd8e1322e34d2fdd5abc22e79cf6d2bd5e`。

## 2026-12-15 职责复核

用户确认沿用 DSH 原生能力，取消 Bento 独立的 100 MiB 传输承诺。以下为证据复核，未新增集群演练。旧镜像仅采信未依赖 PDF 扩展及整读补丁的环节。原生版本相同，文件写入来源可不同，卷归属、授权路由与持久数据挂载契约保持一致。

- BEN-05-05 通过。本轮原生附件回执与重挂摘要一致。[原生重连](BEN-05-09-DSH-RECONNECT-VERIFICATION.md)验证原会话附件 ID、摘要与重开。[停止和释放](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md)只采信原卷与已有文件持续可读。附件不会自动另存为指定文件。
- BEN-05-08 通过。[双成员分卷](BEN-05-08-PDF-PATH-OWNERSHIP-VERIFICATION.md)核对同名不同内容、成员绑定及各卷字节变化。[跨成员拒绝](BEN-01-03-SAVED-PDF-ISOLATION-VERIFICATION.md)及[原生文件树与下载](BEN-12-01-PDF-RECOVERY-DOWNLOAD-VERIFICATION.md)核对授权和隔离。卷内文件用量证据不用于证明总容量上限。
- BEN-12-01 通过。上述下载记录中重开后的原生读回和菜单下载只采信原生边界内的样本。多类型及无扩展名文件沿用本轮摘要。旧版搜索框及放宽整读上限的成绩不计入。
- BEN-05-03、BEN-05-07、BEN-12-02 待验证。旧扩展决定的响应和冲突结果不能证明当前代理在失败、中断、改删竞争时与原生一致。须比对上下游、卷与对照成员。
- BEN-05-06、BEN-11-01 受阻。需验证实际卷容量执行、单成员耗尽、对照成员可用和清理复用。BEN-12-03 受阻，需先核准各方向大档，独占测并发、资源回落及对照完成率。上传 32 MiB 加 1 字节仅为成功样本。
