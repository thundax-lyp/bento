# BEN-05-08 PDF 路径与归属限制

按修订后的判据核对两名成员同名导入。两份文件分别为 375 和 377 字节，分卷核对内容与配额。未新增拒绝路径实测。相关 PR [#170](https://github.com/thundax-lyp/bento/pull/170)。

## 2026-12-14 验收结论

**BEN-05-08 通过。** 需求负责人确认按[修订后的验收证据](../../10-requirements/BENTO-REQUIREMENTS.md#ben-05-workspace-文件连续性)判定。保留一个场景，按上传入口、服务端保存目录和双成员实际落盘结果验收。原标准要求本场景直接验证异常请求，以下两轮记录保留当时的判定。

- [上传组件](../../../deploy/images/dsh/pdf-import/client.mjs)只提供本地文件选择。[服务端扩展](../../../deploy/images/dsh/pdf-import/host.mjs)在注册上传处理器时固定使用 `/workspace`。在 `6fc6113b762d3789e65f230833f0e3db54d66fa3` 上复核，两份模块摘要与第二轮运行包 extension 一致。
- 本机受控包 `BEN-05-08-B-R3.tgz`（SHA-256 `11530886e6a5dbedf9e1973b23f2cbf326dd3d13bc5613fd25ef60431c8c34e3`）含组件测试和日志。B 线维护者在原测试目录执行 `node check.mjs`，使用 React 18.3.1、Chromium 160.0.8195.19 和第二轮两个样本。分别从不同目录选择同名的 `会议 记录.pdf`，两次上传的查询字段均只有 name 和 sha256，均返回 201。各临时根目录仅有对应文件，逐字节比对一致。此处浏览器请求由本地处理器接收，真实部署依据为下文双集群记录。
- 第二轮的两组成员、Workspace、PVC 和实例绑定稳定。两个同名文件分别为 375 和 377 字节，读回与各自输入一致，逻辑用量分别增加 375 和 377 字节，均无暂存残留。
- **证据边界**　当前部署未复测越界和跨成员拒绝及拒绝后的无副作用。同名冲突 409 仅证明同名保护。历史隔离测试限于原版本。服务端保护要求及 [K8S-P06 生产准入](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p06-文件能力配额与并发竞争)保持不变。

## 2026-12-14 B 线 A04 第二轮复验

**按当时标准受阻。** 两名新成员各自完成导入、取消同名覆盖、改名重试及原生读回。两次 409 均属于同一成员的同名保护，不能证明路径越界或归属拒绝。对照 [BEN-05-08](../../10-requirements/BENTO-REQUIREMENTS.md) 和[证据沿用规则](../../00-governance/VERIFICATION-RULES.md)，复查至 `51c088a` 的证据仍未找到当前部署适用的两类拒绝及其前后其他路径、文件、暂存和配额不变的完整记录。本轮未执行这两类访问。补齐这些合规观测后再判定。

### 版本及运行记录

任务分支 `063b78b7521dea72b29a57481422d45975942ddf`，含主线 `51c088af3eeb61accd97b7bacb2775f043917427`。与 `9a2275c` 比较 apps 和 deploy 无差异。按下节规格另建双 K3s、HTTPS、Keycloak、双 Server、CSI HostPath 和 #159 原生 DSH。运行镜像、双 Server 进程、Node、启动脚本和两端 PDF 扩展摘要与首轮一致。原始输出 versions.log、ready.json、extension 和卷盘点文件分别留存。

两端 Pod 在 08:40:51 UTC 启动，08:42:02 Ready，耗时 71 秒。门户首次显示 DSH 启动失败，就绪前重试仍未在浏览器等待期内进入。就绪后分别重新登录，WebSocket 均为 101。未调整产品超时，冷启动原因未确定。

### 复跑与结果

1. 在独占环境用两份临时身份分别执行 `node "$RUNNER" open "$MEMBER"`。两端使用独立 Chromium 进程，按[生命周期助手](../../../scripts/acceptance/ben-a02-lifecycle.mjs)上传并读回。每阶段等两个成员的标记均出现，执行 `bash meter > "$PROOF/$PHASE"`。依次完成 before、initial、cancel、rename，前三阶段盘点后在运行目录生成对应的 `$PHASE.go` 空文件再继续。
2. 两端首次上传各自的 `sample508.pdf` 均为 201。另选同名不同内容文件，均收到 409 file_exists 并取消覆盖。对比 initial 和 cancel，两个卷内原件的 inode、修改时间、大小和 SHA-256 均不变。原件均能完整读回。将各自候选内容改名为 `next508.pdf` 再上传，均为 201，内容与取消时的候选摘要一致。六次原生读回均为 200 且摘要与对应输入一致。
3. 对照 binding 与 final.binding，两组成员、Workspace、卷和实例映射均不变。按下节逻辑字节口径，四阶段分别为 375 字节样本所在卷 0 → 375 → 375 → 750，377 字节样本所在卷 0 → 377 → 377 → 754。暂存目录始终为 0，Workspace 上限均为 1048576 字节，盘点时无在途导入。两卷整体磁盘用量均为 92 → 116 → 132 → 152 KiB，含 DSH 运行数据，未据此判定卷内所有内容不变。

受控包 `BEN-05-08-B-R2.tgz` 的 SHA-256 为 `4f78d757eb20e83b9331194e738b38cfc2877426084d1023512f9cf3fd4df13f`。仅限 B 线获准维护者访问。包内含 run.mjs、scripts、四阶段盘点、样本及浏览器日志。临时环境、身份、卷、网络及转发已释放，复跑需重新分配。

## 2026-12-14 B 线 A04 正常导入补证

**按当时标准受阻。** 本次核准两名临时成员各自正常导入、读回和卷计量。未执行路径探测、跨账号访问或会话交叉使用。下文 `cc1e56c` 的拒绝与无副作用观测来自独立临时挂载，早于 [#159](https://github.com/thundax-lyp/bento/pull/159) 的导入变更和 [#164](https://github.com/thundax-lyp/bento/pull/164) 的 Gateway 变更。[入口隔离](BEN-01-03-SAVED-PDF-ISOLATION-VERIFICATION.md)、[配额边界](BEN-05-06-PDF-IMPORT-LIMITS-VERIFICATION.md) 和 [双卷正常导入](BEN-02-02-OPEN-VERIFICATION.md) 均未补齐当前组合下的拒绝及无副作用证据。恢复判定需可追溯到适用构建、入口及存储的合规记录，同时覆盖路径限制、归属拒绝及拒绝前后其他路径、文件内容、暂存和配额不变。

### 环境与复跑

- 起点 `08f59ce6a317038ec21127a5e4076ed1743d37b9`，同步 #166 至 `d6e5e4c4cd952f0c229b9b2f2b3c2a61f8635579`。与 Server 构建 `9a2275c` 比较，apps 和 deploy 无变化。两副本 imageID 均为 `875bb86412258ac97cdfcbe21593cff901c2cdb967c2c8f55e90d17d65cf4f8b`，运行二进制 SHA-256 均为 `01f87cac8d649fd1c95f2ffc81a9a4ca70a9d2229bee46ff0288fc93f749774c`。
- 独占双 K3s v1.34.1+k3s1，NGINX 1.27 HTTPS、临时 Keycloak 26.8.2 realm、PostgreSQL 17、Agent Sandbox v1.0.10、CSI HostPath v1.17.1，两个动态 1 GiB RWOP 卷。未覆盖 Longhorn。两份 DSH 为 `29d5036` 的 0.2.2-rc.5、Node.js 24.19.0，imageID 均为 `0b1b21be344f2f7a6d9a15180de105816dabbb318a742546695b5a59f3e592e1`。两端 host.mjs 和 client.mjs 摘要均与仓库一致。

1. 在独立双集群部署上述镜像。用 `kubectl get nodes`、`kubectl get sc,pv`、`kubectl -n bento-sandbox get pvc,pods` 核对节点、驱动和绑定。用 `bash versions` 记录 Pod imageID 与运行进程摘要。按 Workspace 记录关联两组独立 PVC、PV 和 Pod。
2. Chromium 160.0.8195.19 固定临时证书公钥。两名成员分别用独立浏览器登录自己的门户，运行 `node "$RUNNER" open "$MEMBER"`。两次冷启动均显示 DSH 启动失败，第二次观察到 `pending_confirmation` 转为 `preparation_failed`。未确定根因。Pod 就绪后分别重新登录打开成功，WebSocket 101。未更换卷。
3. 两端就绪后运行 `bash meter`。逐成员运行 `node "$RUNNER" initial "$MEMBER"`，调用[原生上传和读回](../../../scripts/acceptance/ben-a02-lifecycle.mjs)导入不同内容的 `sample508.pdf`。再次运行 `bash meter`，核对卷、文件及摘要。按[导入扩展](../../../deploy/images/dsh/pdf-import/host.mjs)递归统计普通文件逻辑字节，排除根下 DSH Home 和匹配暂存规则的目录，另计暂存目录数。对比前后绑定，确认未变。

### 实测与交接

两端上传均为 201，回执路径均为 `/workspace/sample508.pdf`，原生 readBytes 均为 200。每卷只有本成员的一份计量文件，输入、回执、原生读回及卷内文件的 SHA-256 分别一致。

- 成员一从 0 到 377 字节，`4f31d139cc8b8252420b71d8b52d59220af91fd201850a8a82a5e87ca8e0029c`。
- 成员二从 0 到 375 字节，`6de33b384fdaeff08c0b39ca81f7aea5ccb7d350a8a8c9ece22ea213b0dbfaf6`。
- 两卷前后暂存目录均为 0。`du -sk /workspace` 均从 92 到 116 KiB，包含运行时写入。limits 前后均为 200，单文件 262144 字节，Workspace 1048576 字节，并发上限 1，inFlight 为 false。接口未提供已用量，以上逻辑用量由卷内清单计算。没有验证额度耗尽。

B 线受控运行包 `BEN-05-08-B.tgz`（2026-12-14，SHA-256 `5b6f8a27d65e10a8ffa7534199416173b46ff3ea1d3fb47f33b9b15d4d660965`）仅限获准访问该线的维护者。核对 bindings、before、after、extension、http、浏览器日志和 cleanup.log。打包时同名脚本覆盖版本输出，versions.excerpt 为终端回读摘录，脚本另存 versions.sh。复跑需重新分配隔离环境和临时身份，按运行包 run.mjs 适配本线入口及证书。临时容器、卷、网络、转发和访问材料已清理。

## 2026-12-11 隔离验证

本轮补测 BEN-A04 的 PDF 上传入口归属和目录边界。基线为 `cc1e56cbbc87d90d5f6fce64658bbd7374caeba7`。沿用原生 DSH PDF 扩展和 Gateway 的环境会话授权。通过签名测试 OIDC 登录两个受邀成员，经隔离 HTTPS 门户兑换各自的环境访问票据。每个 DSH 容器使用独立 `/workspace` 临时挂载和独立 DSH Home，仅使用合成 PDF。

## 实测结果

2026-12-11 在 Bento A 本机 Docker Desktop 上完成双账号浏览器验收。使用 Chromium 158.0.8127.18、Go 1.25.3 竞态检测和 PostgreSQL 17。DSH 为 0.2.2-rc.5，容器使用 Linux arm64 和 Node.js 24.19.0。

| 场景                                                | 结果                                                                                                                                                                       |
| --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 卷外绝对路径、越界相对路径、嵌套目录、反斜线形式    | 五类路径的上传及查找分别返回 400。上传使用规范完整保存路径也返回 400。                                                                                                     |
| 指向卷外测试文件的卷内符号链接                      | 上传返回 409。按链接文件名或完整路径查找均返回 404。                                                                                                                       |
| Alice 请求 Bob 的导入、三种查找和原生二进制读回入口 | 无环境凭据或使用 Alice 的有效环境凭据，合计十次均返回空响应体的 401。Alice 在自己的环境查找 Bob 的文件名返回 404。                                                         |
| 拒绝前后文件和计量                                  | 两个 Workspace 及卷外测试目录的树、inode、修改时间、文件大小和 SHA-256 一致。符号链接目标保持一致。Workspace 常规文件逻辑字节分别保持 755 和 751，额度配置和在途状态一致。 |
| 合法请求复验                                        | 两个成员仍可按文件名及完整保存路径查找原 PDF 并读回原摘要。两人均通过原生界面导入新 PDF，HTTP 201，新回执、文件及原生读回的字节数和 SHA-256 一致。                         |

Alice 上游共收到 9 次上传、12 次查找、3 次二进制读回。Bob 上游只收到本账号的 2 次上传、4 次查找、3 次二进制读回。计数包含同一环境内的有效与无效请求；十次跨域拒绝均未转发。

- Linux arm64 清单 · `sha256:4d53840eb498e77742cd8e3088c2a7b09825a810070a83cabedc8212656fcf12`
- Linux arm64 配置 · `sha256:bf90ec07186a74e7a003d678e7f1ed5a1f2bf8823b12e1c1df7051e46b115a24`
- 镜像索引 · `sha256:e6561896ccd9ebfc1e8619e5f509cd963d629ca81b58703dc47874f5ade40555`

## 执行与清理

```sh
node scripts/acceptance/ben-01-03.mjs /path/to/playwright-core/index.mjs /path/to/chromium
node --test deploy/images/dsh/pdf-import/host.test.mjs
npm run check
```

运行器为每次验收构建当前 checkout 的 DSH 镜像，使用随机的 `bento-l2-ben0103-` 前缀建立两个 DSH 容器和一个 PostgreSQL 17 实例，结束时按本轮名称清理容器和镜像标签。Go 验收以竞态检测启动实际 Server 和 HTTPS Gateway。浏览器在独立上下文通过原生界面导入，使用当前 DSH 会话读回。另用容器文件系统快照和按账号记录的上游请求计数验证副作用与转发结果。 [验收运行器](../../../scripts/acceptance/ben-01-03.mjs) · [浏览器用例](../../../scripts/acceptance/ben-01-03-browser.mjs) · [Gateway 验收](../../../apps/bento-server/internal/server/workspace_file_isolation_browser_test.go)

## 已有证据与目标缺口

- PR #75 在两个原生 DSH 实例上验证跨账号元数据和原生二进制读回均由 Gateway 拒绝。 [隔离证据](BEN-01-03-SAVED-PDF-ISOLATION-VERIFICATION.md) · [PR #75](https://github.com/thundax-lyp/bento/pull/75)
- PR #79 验证扩展的单文件限额、Workspace 容量和在途限制，包括 Workspace 只剩 1 字节时拒绝写入且容量、清单和摘要保持原状。 [配额证据](BEN-05-06-PDF-IMPORT-LIMITS-VERIFICATION.md) · [PR #79](https://github.com/thundax-lyp/bento/pull/79)
- 核准目标仍须用组织 OIDC 双账号、HTTPS Ingress 和环境通配域、实际 Workspace PVC 与相应 CSI、以及平台到沙盒的私网连通复验同样的入口和边界，并核对目标卷计量。

## 历史验收记录

- BEN-A04 文件异常 · [卷写入失败](BEN-05-03-WRITE-FAILURE-VERIFICATION.md)、[导入中断与回执丢失](BEN-05-07-PDF-IMPORT-INTERRUPTION-VERIFICATION.md)。路径与归属限制已通过隔离双账号验证。核准部署的真实 HTTPS 入口、组织 OIDC、实际 Workspace PVC 和目标卷计量待联验。
