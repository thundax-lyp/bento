# BEN-12-01 PDF 找回与浏览器下载

## 范围

BEN-12-01 属于 P05。本轮覆盖当前 PDF 导入配置下的后续会话找回、原生 DSH 读回和浏览器下载。已部署的 DSH `0.2.2-rc.5` 工作区文件菜单通过会话范围内的 `workspaceFiles.readBytes` 取得原件，并用原文件名发起浏览器下载。复用现有 PDF 查找和原生下载，无新增传输接口。 [需求与验收条件](../../10-requirements/BENTO-REQUIREMENTS.md#ben-12-生产文件管理与传输) · [原生文件菜单实现](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/client/ui-file-actions/src/client/context-menus.tsx)

## 环境与复跑

2026-12-11 在 A 线、基线 `91d4145890e5ad0c185cb16d1e72cc4db7e5d602` 上，使用隔离 PostgreSQL 17、签名测试 OIDC、Bento Server 的实际 HTTPS 门户与 Gateway、Chromium 160.0.8195.19 和两个独立的容器 Workspace 卷。测试 Provider 把每位成员绑定到各自的原生 DSH 容器。

```sh
node scripts/acceptance/ben-01-03.mjs /path/to/playwright-core/index.mjs /path/to/chromium
npm run check
```

双账号从门户打开环境并用导入控件各保存一份 PDF。关闭初始浏览器上下文，从新的上下文重新完成登录和环境票据兑换，在 DSH 选择卷根 `/workspace`。核对路径和导入限制的显示，分别按名称和原路径查找，在原生文件菜单下载。比较浏览器保存文件、DSH 二进制读回和源件的 SHA-256，并比较前后原卷盘点。双账号各自的原生文件栏只显示自己的样本，跨账号请求沿用现有 HTTPS 隔离断言。测试退出后清理独占容器、卷和镜像标签。 [浏览器验收](../../../scripts/acceptance/ben-01-03-browser.mjs)

## 实测结果

`TestSavedPDFIsolationBrowser` 在 Go 竞态检测下通过，测试用时 24.63 秒。构建运行 `linux/arm64` DSH 镜像，镜像摘要 `sha256:cef368bebe3c76fd8503a7711f2a7bc08fa03ac6d2d27673d04351ec395e5eda`。浏览器脚本 SHA-256 为 `e0fe3bbd93948552f69b5150c9f6c98842efb437ccd5aa78c7f5e2275c0cf93c`。

| 测试成员 | 原路径                           | 字节数 | 源件、卷文件、下载与 DSH 读回的 SHA-256                            |
| -------- | -------------------------------- | ------ | ------------------------------------------------------------------ |
| Alice    | `/workspace/alice-isolation.pdf` | 373    | `c6595b2509efabb064726de6e7542c12a998f1760b47754e5d61b52f0268b202` |
| Bob      | `/workspace/bob-isolation.pdf`   | 371    | `92e3db4f1577d0d3aea66377d80b141d80c40bd6b801cb9cf060664d1df96de5` |

两次原生下载均保留文件名。界面显示单文件 256 KiB、Workspace 导入额度 1 MiB 与单在途导入。找回和下载后，两卷盘点及额度响应一致。跨账户请求与无凭据请求合计收到 10 次空正文 401，Alice 在自身环境查询 Bob 文件返回 404。每个账号的上游共收到四次二进制读请求，含一次原生下载，两人均可继续查找、读回和导入。

前一轮已分别取得两个真实下载，旧断言仍按三次二进制读请求计数，因此整套用例失败。将每账号下载产生的一次原生读取计入预期后，整套重跑通过。

## 既有证据与待验范围

BEN-A02 已在隔离双集群证明停止和释放后原 PVC/PV、原路径与新 DSH 会话读回，属于生命周期证据。在核准目标上需从停止或释放后重开，联合执行查找、原生下载和 DSH 读回，并核对相同的原卷绑定与源件摘要。生产支持的文件类型、大小和目标 CSI 待核准。 [BEN-A02 隔离双集群验收](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md)

## 历史验收记录

BEN-12-01 的当前 PDF 路径复用原生 DSH 下载。隔离用例覆盖后续会话的按名与原路径找回、浏览器保存、原始字节读回和双账号隔离。生产类型与大小、目标 CSI 及关停后重开的联合结果待核准验证。

## 2026-12-15 C 线三档 PDF 隔离复验

BEN-12-01 仍受阻。隔离环境已验证单成员逐件导入、后续会话按名称和原路径找回、原生下载与 DSH 读取。100 MiB 在修复前可保存和定位，但无法整件读回或下载。

### 版本和前置条件

基线 `f8cf4738baa154318de537658ef145199ed89ba9` 的 DSH 镜像 ID 为 `sha256:db13f6f3e5dfd2c0e5c8d1451d397cab8199ac183c8cc9f3084eb1713b4beb28`。用同一基线加 [启动脚本](../../../deploy/images/dsh/start.mjs)、[读取配置](../../../deploy/images/dsh/read-limit.mjs) 和 Dockerfile 改动构建，随后提交为 `c429b2425473813d9b24b7375e319d4591b78cc5`。修复镜像 ID 为 `sha256:9281d4b32b29f2aa5b2d3ddd73080cbe2c11e0b8f6f46d95dc69a7febb75eda9`。两次均用 `docker build deploy/images/dsh` 构建 linux/amd64 镜像。DSH 0.2.2-rc.5 的文件菜单和会话 RPC 均使用无 range 的 workspaceFiles.readBytes，workspace-files 默认整读上限为 32 MiB。修复后本轮启动配置实查 maxFileBytes 为 104857600。该配置影响整个文件服务，包含非 PDF，未改变文件导入规则。

Chromium 160.0.8195.19、Go 1.25.3 测试进程内 HTTPS 门户和 Gateway、PostgreSQL 17.12、测试 OIDC 与测试 Provider。独立远端容器卷通过端口转发接入。每轮重新创建容器和卷。单文件 104857600 字节、Workspace 10737418240 字节、单在途，已比对生效值。未使用目标 CSI 或组织身份。

### 复跑与结果

1. 用 `node --test deploy/images/dsh/read-limit.test.mjs deploy/images/dsh/pdf-import/host.test.mjs` 检查配置生成和导入行为，20 项通过。
2. 基于 [浏览器夹具](../../../scripts/acceptance/ben-01-03-browser.mjs) 和 [Go 入口](../../../apps/bento-server/internal/server/pdf_isolation_browser_test.go) 使用临时测试覆盖文件，运行 `go -C apps/bento-server test -overlay=<overlay.json> -race -count=1 -v -run '^TestSavedPDFIsolationBrowser$' ./internal/server`。仅三档正常路径，未将临时夹具纳入仓库。调整测试容器的两个 PDF 限额，使用 sizedPdf 在 trailer 前补空白，按表中顺序由同一成员从门户打开 DSH，逐件通过文件选择控件上传。检查 201、界面保存路径、卷内长度和摘要，关闭初始浏览器上下文。
3. 每件新开浏览器上下文重登，在 /workspace 创建 DSH 会话，用 [readPdf](../../../scripts/acceptance/ben-a02-lifecycle.mjs) 的 RPC 流程把测试附件上限调为 100 MiB，在浏览器内核对完整 Blob 的长度、SHA-256、路径、偏移和 EOF。按文件名、原路径分别查询，均返回 200 且路径和字节数正确。右键原生文件菜单下载，核对保存名、字节数与摘要。全部完成后卷快照不变。
4. 按[计时设计](../../30-designs/TIMEOUT-AND-TIMING.md)的三档评审预算作单样本对照。以 Playwright 进程单调时钟从上传请求事件计到页面确认，从触发菜单下载前计到浏览器保存完成，单步观察 120 秒。下表为修复后结果，四份摘要分别来自源件、卷、DSH 和浏览器。每档各方向只有一个样本，不能判定成功率或 P95。

| 原路径                         |      字节 | 上传 / 下载（秒） | 评审预算（秒） | 四处一致的 SHA-256                                                 |
| ------------------------------ | --------: | ----------------: | -------------: | ------------------------------------------------------------------ |
| /workspace/alice-isolation.pdf |   1048576 |     0.375 / 0.134 |              3 | `a8345f9545eac360e462a0b3ce597f4737edf4b9beb21f515bdfae9f38405c25` |
| /workspace/10-isolation.pdf    |  10485760 |     1.777 / 0.203 |             10 | `a1aea2a4a28a0a890373c19cfa872a8cd154b314666f7af0314ab3124b740bd7` |
| /workspace/100-isolation.pdf   | 104857600 |    12.293 / 1.543 |             60 | `ed875359fbb5fa40917ae56851e1aa92b9030043c07c0fc045636c78782b71e6` |

### 失败记录与剩余范围

基线双账号小文件读回和下载成功，后续拒绝响应头检查在浏览器脚本第 217 行失败，未判整套通过。三档首次尝试读取 Playwright 响应 JSON 失败，改用 201、页面确认和独立卷校验。第二次上传计时漏匹配查询参数，复用侧栏时等待 10 MiB 文件操作超时。修正请求匹配并逐件新开上下文后，基线 1 和 10 MiB 成功，100 MiB 上传 10.919 秒，卷内摘要 `aad4a304bf7df6839a19d2e8f2bfee433eb73e73dd1c08a3a9f1e8204ba12759`，定位成功，整读失败，120 秒未收到下载事件。更换修复镜像和新卷后，同一三档流程通过，测试用时 45.95 秒。

仍需产品和运维核准目标部署或等效环境、文件档位、下载入口、负载与指标。在目标上联验关停重开、原卷绑定和并发下的内存及性能，并单独复核拒绝响应头。未沿用其他任务的模拟核准。[K8S-P06](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p06-文件能力配额与并发竞争)
