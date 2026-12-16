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

## 2026-12-16 容量与并发传输复验

BEN-05-06、BEN-11-01、BEN-12-03 的判定见[共享入口验收结果](#最终结果)和[内存实测](#共享入口内存实测)。以下按时间保留各轮实验的局限。双卷复验步骤见[环境指引](../../../ENVIRONMENTS-GUIDE.md#共享-gateway-与硬限额卷复验)。

### 环境复核

- bento-l1：Ubuntu 24.04.5 amd64，K3s v1.37.2+k3s1，单节点 Ready；唯一 StorageClass 为默认 `local-path`，`rancher.io/local-path`，回收策略 Delete，不支持扩容。
- Docker daemon 中无运行中的 `bento-l1` 容器，已有若干带 `bento-l1` 前缀的历史镜像和网络；本轮没有使用或更改它们。
- 该账号不能读取 K3s kubeconfig；经账号密码 SSH 和 TTY sudo 读取。未读取或保存 kubeconfig 内容。

### PVC 容量探针

首次 `kubectl create pvc` 因该 kubectl 不支持 `--storage-class` flag 失败。trap 删除了临时 namespace。随后改用 YAML manifest 重跑，创建 `bento-codex-files-20261216` namespace、16 MiB `local-path` PVC 和 BusyBox 探针 Pod，执行：

```sh
dd if=/dev/zero of=/workspace/probe.bin bs=1M count=32 conv=fsync
df -h /workspace
du -h /workspace/probe.bin
```

32 MiB 写入成功。挂载报告整台主机文件系统 9.7 TiB，探针文件为 32 MiB，判定 `PVC_LIMIT=not_enforced_by_local_path`。这证明该开发 StorageClass 不执行 PVC 请求容量硬限制；它不能支持 BEN-05-06、BEN-11-01 的卷满及清理复用断言。未尝试把共享主机文件系统写满。

### 清理

退出时的 trap 删除整个临时 namespace 并等待完成。结束回读返回 namespace NotFound；没有匹配本轮 namespace 或 PVC 名称的 Pod、PVC、PV。既有 namespace、StorageClass、Docker 对象与 K3s 服务未修改。Docker daemon、K3s 配置和主机文件系统均未调整。

### 判定与未完成项

此次只验证了存储上限前置条件，未运行 Bento/DSH 双成员或传输测试。Readiness 三项维持原状态。把 PVC request 当作逻辑用户配额会在该环境中失效；要完成目标需使用具备硬容量保证的隔离 CSI，或评审并实现可拦截所有 DSH 写路径的通用配额层。BEN-12-03 还需同版本 DSH 原生上传/下载并发与对照成员实测。本次没有更改产品架构、共享存储配置或生产状态。

## 2026-12-16 本机原生 DSH 双容器复验（未完成）

同一起始提交，脚本 SHA-256 为 `681994598e3eea4017555d6edc82f0eac4c2f1244f9d43e57cf0d2b3d6bb7815`。本轮 SSH 登录失败，未改远端。仅在本机 Docker Desktop 用两个断网容器，各限内存 1 GiB、独立 tmpfs 128 MiB。复用本机 DSH 0.2.2-rc.5 基镜像 `6fd763edb365`，覆盖启动器和工作目录配置，不加载旧读限制补丁。需 cgroup v2。

```sh
printf 'FROM bento-a-ben0801:dsh\nCOPY start.mjs workspace.patch.yml /opt/bento/\n' | docker build --network=none -q -t bento-l1-codex-files:0c08d08 -f - deploy/images/dsh
BENTO_TEST_DSH_IMAGE=sha256:ba07e4644a6c8d8afde2a2ef2764bb8d6d1d2d878766b7cf915d7888cce06330 node scripts/acceptance/ben-file-capacity.mjs
docker ps -a --filter name=bento-l1-codex-files
docker image rm bento-l1-codex-files:0c08d08
```

复跑使用本次构建输出的镜像 ID。脚本退出 1，最后断言为 `client did not receive an identifiable storage limit`。回读无本轮容器。

- BEN-05-06：Alice 预写 4 KiB 附件，再占用 112 MiB。上传期间可用块最低为 0，失败后可用 16328 KiB，清理后 131016 KiB。重试成功，原附件三次独立摘要核对一致。
- BEN-11-01：两次上传请求重叠 67 ms。Bob 成功 1/1，Alice 仅收到 ECONNRESET，无 HTTP 应答，客户端无法辨认容量不足。不得把任意断连映射为卷满。需上游提供明确错误或取得与请求关联的可靠存储证据，再经 Gateway 验证。
- BEN-12-03：上传样本 33554433 字节，Bob 和 Alice 重试落盘 SHA-256 均为 `257af1536d2610f6ea686912d54de909d05a89a965ae80a4503c309bfe9407e7`。下载各 33554432 字节，重叠 449 ms，2/2 摘要为 `edeadec8f638055689d5be63b4bcf2654fb64bf91fb6651e9a924f052a9c7db0`。下载前、传输采样峰值、完成后 1 秒的 memory.current 依次为 Alice 506421248 / 903806976 / 836386816 字节，Bob 495824896 / 898781184 / 898768896 字节。包含客户端和 tmpfs，未证明回到基线。

两个实例直接访问原生接口，未覆盖 Bento 登录、代理、持久卷、跨成员授权及持续负载。恢复条件包括可执行硬配额的持久卷、可用的双成员 Bento 环境及核准的分方向负载和回落标准。该轮结束时三项仍为部分实现、受阻。

## 2026-12-16 DSH 源码定位与 Gateway 对照（未完成）

基线仍为 `0c08d08` 加工作区修改。脚本 SHA-256 为 `dedcf9f98c1bcb23050a52bedfde74ddcb507caa68dc639f045ee483904937a1`，Gateway 测试夹具 SHA-256 为 `177f035ae6db313e6dd1c6ff20e59922722a5942af8ce4a1a4e5b5ab587d6a26`。本机 Docker Desktop arm64，Node 22.23.2，Go 1.25.3。使用与上轮相同的基镜像、工作目录和容器限制。每个断网容器内部运行一套真实 Gateway 和 DSH，测试身份、绑定和内存授权存储由夹具提供，走票据交换和 HTTP 反向代理。未覆盖共享 Gateway、真实登录、浏览器提示和持久卷重挂。

### 原因及职责

在基镜像的 `/usr/local/lib/node_modules/@deepseek-ai/dsh/node_modules/@deepseek-ai/` 下对照 0.2.2-rc.5 的 TypeScript 与运行时 JS。

1. `dsh-client-file-upload/src/index.ts:127` 将流交给附件存储。`dsh-attachment-local/src/store.ts:326–346` 写临时文件，出错后清理并包装为 `ATTACHMENT_WRITE_FAILED`，原始错误留在 cause。
2. `dsh-client-file-upload/src/index.ts:236–244` 只向外传递通用 reason。`src/http-route.ts:46–72` 准备 HTTP 200、`ok:false` 的 JSON。即使送达，通用写失败也无法区分空间耗尽。
3. `dsh-client-connection/src/http-bridge.ts:97–126` 对未读完的流设置关闭连接，调用 `res.end()` 后立即 `req.destroy()`。诊断记录为 `unread 200`。客户端仍在发送，响应可能丢失。本次直连得到 ECONNRESET，经 [Gateway](../../../apps/bento-server/internal/gateway/gateway.go#L243) 得到 502。
4. DSH 应在上传失败时可靠交付错误，并只对确认的空间或配额错误提供稳定、可展示的分类。需考虑未读请求体的大小、时限、取消及背压。Bento 负责实际卷上限、代理透传和成员隔离。不能把所有重置、502 或通用写失败转换成卷满。

### 原版复现及结果

在仓库根目录执行。以下为本机 arm64 命令，使用本轮唯一临时目录。两次 node 命令均预期在最后的容量错误分类断言退出 1。

```sh
tmp=$(mktemp -d)
printf 'FROM bento-a-ben0801:dsh\nCOPY start.mjs workspace.patch.yml /opt/bento/\n' | docker build --network=none -q -t bento-l1-codex-files:diag-native -f - deploy/images/dsh
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go -C apps/bento-server test -c -o "$tmp/gateway.test" ./internal/gateway
BENTO_TEST_DSH_IMAGE=bento-l1-codex-files:diag-native node scripts/acceptance/ben-file-capacity.mjs
BENTO_TEST_DSH_IMAGE=bento-l1-codex-files:diag-native node scripts/acceptance/ben-file-capacity.mjs --gateway "$tmp/gateway.test"
docker ps -a --filter name=bento-l1-codex-files
docker image rm bento-l1-codex-files:diag-native
rm "$tmp/gateway.test"
rmdir "$tmp"
```

原版测试镜像 `cea51d5ee314`。输入和摘要与上轮相同。Gateway 实测如下。

- BEN-05-06：原附件 4096 字节，卷满前、失败后、清理重试后独立读盘摘要一致。可用块最低 0，失败清理临时数据后可用 16328 KiB，移除填充文件后 131016 KiB。重试 33554433 字节成功。
- BEN-11-01：两请求重叠 123 ms。Alice 收到 502，无法区分容量错误。Bob 同时上传成功 1/1，耗时 221 ms。独立临时 PostgreSQL 17 上设置 BENTO_GATEWAY_TEST_DATABASE_URL 后执行 `go -C apps/bento-server test -count=1 -v -run '^Test(GatewayPostgres|ConnectionQuotaPostgres)$' ./internal/gateway`，两项均通过。
- BEN-12-03：32 MiB 下载 2/2，重叠 531 ms。Alice、Bob 下载期间采样峰值分别为 888221696、901931008 字节，客户端退出再等待 10 秒后降为 444080128、480813056 字节。两个网络命名空间已建立 TCP 连接均为 0。memory.current 包含测试客户端、文件、DSH 和代理。单轮下降不能证明持续负载达标。

### 诊断变量及结果

只在临时镜像调整同版本编译产物，未修改仓库部署镜像。对照组在 `dsh-client-connection/lib/index.js:89` 计算 requestUnread 后记录未读状态和响应码。临时组用同一输入和脚本复跑。

| 变化                                                                                                     | 直连结果                                    | 经 Gateway                 |
| -------------------------------------------------------------------------------------------------------- | ------------------------------------------- | -------------------------- |
| 保持原逻辑                                                                                               | ECONNRESET                                  | 502                        |
| 未读时先执行 `await request.body.pipeTo(new WritableStream())`，再返回响应                               | HTTP 200，ok=false，ATTACHMENT_WRITE_FAILED | 未测                       |
| 上一步加 `dsh-client-file-upload/lib/index.js:330` 仅当 `error.cause?.code === "ENOSPC"` 时保留该 reason | HTTP 200，ok=false，ENOSPC                  | HTTP 200，ok=false，ENOSPC |

最后一组镜像 `4a7405012479` 运行 `BENTO_TEST_DSH_IMAGE=bento-l1-codex-files:diag-both node scripts/acceptance/ben-file-capacity.mjs --gateway "$tmp/gateway.test"` 退出 0。上传重叠 168 ms、下载重叠 533 ms，连接归零。此实验只定位因果，无界排空请求体不能直接用于生产。恢复正式验收需固定修复版本、硬配额持久卷和核准负载，再走共享入口复验。该轮结束时三项仍为部分实现、受阻。

## 2026-12-16 宿主插件验证（本机通过，正式验收未完成）

当前工作区以 `0c08d08` 为基线。上文的原版对照命令使用该提交的 workspace.patch.yml，当前配置已加载插件。以下命令复验当前实现。宿主插件和运行脚本 SHA-256 分别为 `7ff18474963cc56958ea133efcc5d1867938a5b205cf6865d5b8d5c8a62d75de`、`b33306ad323fc421b36692229402325177d2c076830ddd70b716992be7b944c4`。本机 arm64 按仓库 Dockerfile 构建的镜像为 `sha256:bbeb29273161c6623c4c0dd3316621137519ed433e8f2345ec3a3207eb2f4a56`，DSH 0.2.2-rc.5 安装产物未修改。

[插件](../../../deploy/images/dsh/capacity.mjs) 在宿主服务实例包装 saveFileStream。保留原生授权、临时文件清理、写盘、摘要和回执。遇到 ENOSPC 或 EDQUOT 时按 DSH 的 RemoteError 结构返回错误。避免提前结束迭代关闭输入流，失败后逐块读取剩余数据，累计达到 64 MiB 或等待 5 秒即停止，取消时提前退出。此为失败处理预算，成功上传不受该阈值限制。若超出预算仍有未读数据，原生 HTTP 桥仍可能重置连接。该适配仅覆盖原生普通文件附件流，不涉及图片处理或其他写入路径。

```sh
tmp=$(mktemp -d)
docker build -q -t bento-l1-codex-files:release deploy/images/dsh
export BENTO_TEST_DSH_IMAGE=$(docker image inspect --format '{{.Id}}' bento-l1-codex-files:release)
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go -C apps/bento-server test -c -o "$tmp/gateway.test" ./internal/gateway
node --test deploy/images/dsh/capacity.test.mjs
node scripts/acceptance/ben-file-capacity.mjs
node scripts/acceptance/ben-file-capacity.mjs --gateway "$tmp/gateway.test"
docker ps -a --filter name=bento-l1-codex-files
docker image rm bento-l1-codex-files:release
rm "$tmp/gateway.test"
rmdir "$tmp"
```

单测 6/6 通过，覆盖正常写入和卸载、两类容量错误、普通错误保留、丢弃量限制、超时及取消。两次容器测试退出 0，沿用上轮隔离范围和摘要。直连与 Gateway 的请求重叠时间分别为上传 94 / 159 ms、下载 424 / 465 ms。

| 场景      | 当前镜像实测                                                                                                                   | 正式缺口                                                       |
| --------- | ------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------- |
| BEN-05-06 | Gateway 下可用块最低 0，失败后剩余 16328 KiB，清理后 131016 KiB，原文件三次摘要相同，重试成功                                  | 硬配额持久卷上的复用及重挂                                     |
| BEN-11-01 | 两路径均返回 HTTP 200、ok=false、session/attachment-invalid、reason=ENOSPC。Gateway 下 Bob 上传 33554433 字节成功，耗时 230 ms | 共享入口、硬配额持久卷和浏览器提示。EDQUOT 仅单测覆盖          |
| BEN-12-03 | 两路径各下载 2/2。Gateway 下载峰值 907210752 / 869023744 字节，空闲 10 秒后 481787904 / 478707712 字节，已建立连接均为 0       | 单成员独立 Gateway，仍须核准分方向大档、持续负载和共享入口隔离 |

插件解决了本轮可辨认错误的阻塞。独立 tmpfs 不能证明 local-path 执行 PVC 配额，本轮未修改集群、发布镜像或替换运行中的服务。该轮结束时三项仍为部分实现、受阻。

## 2026-12-16 共享 Gateway 与双持久卷功能验收

用户本轮核准以下功能范围。每成员一块 256 MiB 硬限额磁盘，两个 Chromium 上下文走同一个 HTTPS Gateway。每轮两成员同时上传 32 MiB 加 1 字节，再同时下载 32 MiB，连续五轮。正常传输全部成功，每次不超过 60 秒。单独验证 Alice 空间耗尽时 Bob 的大文件上传成功，Alice 收到明确容量错误。空闲后连接释放，内存低于采样峰值。生产 CSI、持续峰值与生产可用性指标另验。

- [环境脚本](../../../scripts/acceptance/ben-file-capacity.mjs) 在 macOS 创建两块独立 HFS+ 稀疏磁盘，验证容量和不同的卷 UUID。停掉实例、卸载、重新挂载相同磁盘后再启动全新进程，经同一套检查重读。使用独立的回环 PostgreSQL 17 容器。仅删除本轮随机前缀的临时资源。
- [共享入口夹具](../../../apps/bento-server/internal/gateway/shared_capacity_test.go) 使用真实 Gateway、PostgreSQL 授权和连接配额。两名测试成员使用固定身份及 Ready 绑定，通过 Access 签发票据。测试机的 DSH 直接使用同一版本 npm 包、仓库插件和工作目录配置，调整挂载路径与模块绝对路径。两个进程以相同系统账号运行，不验证沙盒级隔离、真实 OIDC 或 Kubernetes 自动分配。
- [浏览器脚本](../../../scripts/acceptance/file-capacity/browser.mjs) 用 Chromium 信任本机测试证书，两个上下文在各自原生页面发起 DSH 请求，核对 HTTP 结果和内容摘要。测试普通附件协议反馈，未将其等同为原生界面具体文案。两端分别计时并核对重叠，服务端独立记录跨 Host 请求重叠。首轮脚本每约 150 ms 采样 Gateway 和两个 DSH 进程 RSS 之和，关页空闲 10 至 20 秒后复查。卷容量由宿主机 statfs 获取。

Docker Desktop 的临时卷探针在 253624320 字节处遇到 ENOSPC，但容器中的 df 显示宿主机容量，重新挂载时 Docker 拒绝访问。该路径不计入通过证据。当前复跑直接在宿主机运行 DSH，只有 PostgreSQL 使用临时容器。工具退出后核对输出前缀对应的容器、挂载点与临时磁盘已释放。

### 最终结果

下列运行记录保留当时的脚本名和摘要。合并入口后的复跑命令见[环境指引](../../../ENVIRONMENTS-GUIDE.md#共享-gateway-与硬限额卷复验)，两个诊断模式仍可独立运行。

**BEN-05-06、BEN-11-01、BEN-12-03 在核准的功能范围内均已实现并通过。** 前两次联验完成后，最后一轮单独复跑，额外对照上传使用独立内容，新增原生回执、文件名、卷满采样和重挂后额外附件检查。以下仅统计这轮。

运行 ID `bento-l1-cap-eb880f39`。源码基线为 `0c08d086c6318be186039394132d6f59911ed3b4` 加下列工作区文件，Gateway 业务代码与基线一致。Node 24.19.0、DSH 0.2.2-rc.5、PostgreSQL 17.11、Playwright 1.66.0、Chromium 160.0.8195.19。测试 HTTPS 证书由夹具自签，浏览器启用测试证书例外，日志含握手拒绝。两阶段均通过了真实 HTTPS 请求。原始产物在本机 `dist/acceptance/bento-l1-cap-eb880f39/`，不随 Git 提交。

| 版本或产物                 | SHA-256                                                            |
| -------------------------- | ------------------------------------------------------------------ |
| ben-shared-capacity.mjs    | `875ba2e8bf1015af558f4ac8772d4cc24cafe6cf9a41059d5a30d03eef2840e5` |
| shared_capacity_test.go    | `9a593989f6475a80236991b8b7dde5ade2b039b1f2cf7ffad5b95ff55aef8102` |
| ben-shared-browser.mjs     | `65d5bc0ee2f7b4844aed0f0dc2c3a4f9d420591e4868b2e9e005af41b58219d6` |
| capacity.mjs               | `7ff18474963cc56958ea133efcc5d1867938a5b205cf6865d5b8d5c8a62d75de` |
| workspace.patch.yml        | `500ec6e12c9b82ab70e26f5fd9899e93faab62cf5ba637ebabe6ae66d499a6ab` |
| 临时依赖 package-lock.json | `45703c01bbcbb8571aeeb711a673004ae7c47c1853cf89104aa4fc47a13fa03d` |
| shared.log                 | `1d349aa38b1916fbd375d3533ea9761f48db29b43d14b6299483f69f2d972dfa` |

**BEN-05-06。** 两块卷格式化后各 268394496 字节，UUID 分别以 C0473DC2 和 00BD2AB6 开头。初始边界文件经浏览器读回。Alice 可用空间从 220114944 降至 17739776 字节，上传期间最低采样 45056 字节，底层报告 ENOSPC。失败没有成功回执，暂存清理后恢复到 17739776，原文件摘要不变。删除填充文件后恢复到 220114944，同名同内容重试成功。全部载荷同名、正常轮次内容不同，每次核对 DSH 回执、字节和卷内 SHA-256。两卷卸载重挂后 UUID 逐一相同，新进程新会话再次核对两卷 11 个附件，浏览器读回两个原路径文件分别用时 158、159 ms。沿用[原生边界](#断言和实测)和本页容器直连证据，版本、原生读限制与文件存储实现未变。插件只改变普通附件容量错误的传递。

**BEN-11-01。** 卷满轮请求重叠 969 ms。Alice 收到 HTTP 200、ok=false、session/attachment-invalid、ENOSPC 和 Workspace storage capacity exceeded.。Bob 上传 33554433 字节，969 ms 成功，额外附件重挂后仍可读。沿用[成员连接及分配上限](BEN-11-01-CONNECTION-QUOTA-VERIFICATION.md)，这些逻辑未变。旧 PDF 配额不计入本轮。

**BEN-12-03。** 浏览器从发起请求至收到上传回执或下载完整字节计时，单位 ms。五轮正常上传 10/10，下载 10/10，均在 60000 ms 内，摘要一致。额外卷满、预读与重挂不计入五轮。

| 轮次 | 上传 A / B | 上传重叠 | 下载 A / B | 下载重叠 |
| ---- | ---------- | -------- | ---------- | -------- |
| 1    | 942 / 941  | 941      | 200 / 200  | 200      |
| 2    | 915 / 922  | 915      | 169 / 137  | 137      |
| 3    | 863 / 870  | 863      | 167 / 186  | 167      |
| 4    | 878 / 872  | 872      | 141 / 141  | 140      |
| 5    | 894 / 887  | 887      | 170 / 164  | 164      |

共享监听器记录上传重叠 6 次、下载重叠 6 次（含卷满、预读），重挂阶段再有 1 次下载重叠。三进程合计 RSS 从 1249984 KiB 达到采样峰值 1402896 KiB，空闲后为 1350864 KiB，低于峰值但仍高于初始值。两阶段活动代理请求与 PostgreSQL 连接槽均归零。TestSharedCapacity 分别用时 33.03、8.13 秒，均 PASS。脚本退出 0，回读确认无本轮容器和磁盘挂载。该结果不改变 local-path 的已知限制，不覆盖生产存储、峰值或长期内存趋势。

### 共享入口内存实测

2026-12-16 独立复跑 `bento-l1-cap-0a879ced`。沿用上文版本、双磁盘、共享 HTTPS Gateway 和五轮 Chromium 验收条件。预读、卷满、五轮正常传输和重挂读回均通过，两个阶段的代理活动请求及连接槽均归零。下表只统计负载阶段及关页后的原进程，重挂使用新进程。

[独立采样线程](../../../scripts/acceptance/file-capacity/rss.mjs) 按 PID 读取 macOS ps 的 RSS。目标间隔 40 ms，共 881 次，实测间隔中位数 41 ms，最长 74 ms。Gateway 列含 Go 测试宿主，两个 DSH 各统计主进程，未计 Chromium、PostgreSQL、采样工具和其他子进程。RSS 会重复计入共享页，合计表示同一次采样的三进程读数之和。短于采样间隔的峰值可能漏记。

单位为 MiB，原始记录为 KiB。基线在两个浏览器会话就绪后、首次预读前采集。各时点取同一次采样。

| 时点                | Gateway | Alice DSH | Bob DSH |   合计 |
| ------------------- | ------: | --------: | ------: | -----: |
| 预读前              |    20.4 |     412.9 |   475.7 |  909.0 |
| 合计峰值（0.33 秒） |    20.2 |     654.1 |   681.4 | 1355.6 |
| 关页后 1.02 秒      |    18.4 |     626.6 |   565.4 | 1210.4 |
| 关页后 5.04 秒      |    18.4 |     626.6 |   565.4 | 1210.4 |
| 关页后 10.04 秒     |    18.4 |     601.6 |   537.2 | 1157.2 |
| 关页后 20.01 秒     |    18.4 |     602.7 |   538.3 | 1159.4 |

关页约 20 秒后，合计比负载峰值减少 196.2 MiB，与预读前的差值为 +250.4 MiB。满足低于峰值的核准条件。单次短测不能判定长期泄漏或稳定内存预算。

以下按各阶段两个浏览器中最早的请求开始至最晚的响应完成划分。前三列分别取各进程在该时段内的最高值，可能出现于不同时间。合计峰值独立取同次采样总量的最大值。全程负载包括传输间隙和文件校验。

| 阶段        | Gateway | Alice DSH | Bob DSH | 合计峰值 | 样本数 |
| ----------- | ------: | --------: | ------: | -------: | -----: |
| 全程负载    |    20.4 |     662.6 |   710.7 |   1355.6 |    393 |
| 预读        |    20.4 |     654.1 |   683.9 |   1355.6 |      9 |
| 卷满上传    |    20.1 |     651.1 |   679.5 |   1350.7 |     24 |
| 第 1 轮上传 |    19.8 |     607.9 |   661.1 |   1288.3 |     23 |
| 第 1 轮下载 |    19.4 |     599.2 |   706.2 |   1324.8 |      5 |
| 第 2 轮上传 |    19.4 |     599.2 |   710.7 |   1324.8 |     21 |
| 第 2 轮下载 |    19.0 |     593.1 |   578.9 |   1190.9 |      4 |
| 第 3 轮上传 |    19.0 |     596.6 |   583.1 |   1198.8 |     20 |
| 第 3 轮下载 |    16.6 |     622.8 |   610.1 |   1248.7 |      4 |
| 第 4 轮上传 |    16.8 |     627.5 |   618.5 |   1262.8 |     21 |
| 第 4 轮下载 |    16.3 |     656.5 |   647.1 |   1319.9 |      3 |
| 第 5 轮上传 |    18.2 |     662.6 |   652.6 |   1333.3 |     21 |
| 第 5 轮下载 |    18.1 |     626.2 |   565.0 |   1209.2 |      4 |

本机运行产物位于 `dist/acceptance/bento-l1-cap-0a879ced/`。按[环境指引](../../../ENVIRONMENTS-GUIDE.md#共享-gateway-与硬限额卷复验)运行新版脚本，保存标准输出中的 `rssTrace` 逐点记录与 `memory` 分阶段统计。依赖锁文件沿用前次依赖版本并将安装路径改为相对路径。以下 SHA-256 标识本轮脚本与本地产物。

- `ben-shared-browser.mjs` 为 `3fc633b32fd477518ef76ff8ae589a054d1a78302811e69a08f827d1f19beeb6`。
- `ben-shared-rss.mjs` 为 `7cb111db706d88b0bf8f67db116b14442a0c692d413eaae330c1a445f35305e8`。
- `package-lock.json` 为 `278daa629f856a4265f48223240550b665d1a7bd7ef8a36eec267b824f876744`。
- `shared.log` 为 `7a32cf06d26d019a2a1311642fb3c40308b9dbcf0ea326ed2f3ddee3b213d3cc`。
- `rss.csv` 为 `6eaa2e11b69c02ee95ecd4232692122298961176fe672cce6afa0aaffba91dd2`。

### 按需求合并入口后复验

本轮复验在提交前执行。按下表及上轮摘要核对，宿主插件与配置对应 `5260e73d66e81a2134a8b5bcf54f97538e899789`，合并后的脚本和共享 Gateway 夹具对应 `7dc2f7955e2c61f15e83284a3e1151a703be4ecc`。

2026-12-16 用[统一入口](../../../scripts/acceptance/ben-file-capacity.mjs)分别执行 `--direct`、`--gateway` 和 `--shared`。前两项容器诊断均通过。共享入口运行 `bento-l1-cap-9f9af673` 沿用上轮依赖锁和采样口径，负载与重挂两阶段均通过，活动请求与连接槽归零，本轮容器和挂载均已清理。

- BEN-05-06 与 BEN-11-01 共用卷满轮。Alice 收到 ENOSPC，原文件完整，Bob 同时上传成功。清理后重试、同名附件校验及重挂读回通过。
- BEN-12-03 五轮正常上传和下载分别为 10/10，最慢分别为 1028 和 216 ms。复算 894 次采样，三进程合计 RSS 从 958.7 MiB 达到 1378.2 MiB，关页约 20 秒后为 1178.8 MiB。峰值时 Gateway、Alice DSH、Bob DSH 分别为 20.2、681.0、677.0 MiB。

本机产物保存在 `dist/acceptance/bento-l1-cap-9f9af673/`。以下为复验文件的 SHA-256，采样线程内容未变。

| 文件                      | SHA-256                                                            |
| ------------------------- | ------------------------------------------------------------------ |
| ben-file-capacity.mjs     | `7f2994af5ae60cfd40a24fc6269307fcbc8efae1af0f2ec7e5fb58d0fa55642a` |
| file-capacity/browser.mjs | `f012180d54ef315ce3034fd3c70e53039abcfcdc81055974db8f57103a3df6e0` |
| shared_capacity_test.go   | `48f042aff6fe333f6437734832a3bf961c5ad46317fbe21d727b82ed071eb0c3` |
| shared.log                | `5f8c687841521c5e184168e74965de04b34e45c3db3adeb6e819008c4f1081f3` |
| rss.csv                   | `1afe279f14dda81644bb3945b16476a1e9adde221904c032ade4c7e99abb2a65` |
