# Bento 环境文件填写指引

在当前 checkout 根目录用本地 `ENVIRONMENTS.md` 记录实际环境。该文件由 Git 忽略。Go 版本见 [go.mod](apps/bento-server/go.mod)，Node.js 版本见 [.node-version](.node-version)，运行变量见 [.env.example](.env.example)。在仓库根目录用 `npm ci --ignore-scripts` 安装锁定依赖；启动与检查命令见 [package.json](package.json) 中的 `dev` 和 `check`。

| 要提供的环境   | 在 `ENVIRONMENTS.md` 中填写                                                                                                                                                                                   |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 本地开发       | checkout 路径、Go 与 Node.js/npm 版本，以及构建、运行和检查分别在哪台机器执行。使用 Docker 时填写实际 Docker context；使用远端时填写 SSH 目标、工作目录、访问方式及代理配置。                                 |
| 打包与部署调试 | 写明本环境实际采用的打包、交付和调试过程，包括产物类型、打包命令、传输方式、目标目录或容器、更新与启动命令、启动确认及回退方式。支持多条路径时，注明各自的适用条件。                                          |
| MVP 联调       | 平台与沙盒 Kubernetes 集群的 context 和命名空间，平台入口与 TLS、测试 OIDC、持久状态数据库、Sandbox 控制器、DSH 版本及镜像、私有 Web 路径和 Workspace PVC 的 StorageClass。记录服务端点、访问方式和配置位置。 |
| 测试与验收     | 本次要验证的场景、实际环境、启动及验证入口、测试命令、通过标准、测试账号或凭据位置，以及证据存放位置。生产专项环境按 [Readiness 索引](docs/40-readiness/INDEX.md) 的对应清单准备。                            |

AI 接手时先读取当前 checkout 的 `ENVIRONMENTS.md`，按任务选择其中可用的开发或测试环境。缺少必要配置时标为待填写，已有配置尚未核实时标为待验证。机器地址、账号和凭据只放在本地环境文件或其引用的本地位置。

## 运行配置

- YAML 模式显式设置 `BENTO_CONFIG_FILE`，生产和隔离测试分别选用[生产示例](config/bento.production.example.yaml)与[测试示例](config/bento.test.example.yaml)的副本。示例值须按各自环境替换。建议给配置文件和成员目录、kubeconfig 使用绝对路径；相对路径沿用 Server 工作目录语义，`npm run dev` 的工作目录为 `apps/bento-server`。
- 运行配置按平台入口与状态库、登录与授权、Workspace 与文件额度、Gateway、关停、退出、取回、销毁排序。完整的 YAML 字段与 ENV 名称对照见 [Server 加载入口](apps/bento-server/internal/config/yaml.go)。文件只填需要覆盖的普通参数，未提供的参数继续使用现有 ENV 或代码默认值。同一字段同时出现在 YAML 和 ENV 时，Server 拒绝启动，显式为空的 ENV 同样计入冲突。
- `BENTO_DATABASE_URL` 和 `BENTO_OIDC_CLIENT_SECRET` 由 Secret 或 ENV 提供。Kubernetes 可另建 ConfigMap 存放 YAML，以只读文件挂载，并在 `bento-server-config` 中设置 `BENTO_CONFIG_FILE` 为容器内路径。将 YAML 已提供的普通变量从现有 ConfigMap 移除，避免冲突；节点观察器继续单独注入所需配置。同一部署各副本使用同一配置版本。
- 未设置 `BENTO_CONFIG_FILE` 时，沿用 [ENV-only 示例](.env.example)。[隔离测试 ENV 覆盖示例](test.env.example)可用于 ENV-only 启动。A02 的验收预期值仍由脚本单独读取，与 Server 的运行配置分开注入。

## 测试资源与隔离

在本地环境文件登记实际参数，通过运行器环境变量传入。从 [test.env.example](test.env.example) 选择所需的运行器参数，填入本地 `.env.test` 并在启动前导出。只启用当前场景需要的配置，避免空值覆盖默认值。以下配置只影响测试和演练。使用新建的隔离资源，不把生产或常驻服务改名后用作测试目标。

- [Go](apps/bento-server/internal/testfixture/name.go) 和 [Node.js](scripts/acceptance/fixtures/name.mjs) 使用相同场景名。未设置 `BENTO_TEST_RUN_ID` 时，BEN-05-09 的资源名为 `bento-test-ben0509`。共享主机上每轮指定不同的 1 至 16 位小写字母或数字，例如 `run7` 对应 `bento-test-run7-ben0509`。同一轮的部署、编译后测试进程和浏览器脚本使用同一编号。文中 `FIXTURE_NAME` 取对应场景的生成值，RBD 在场景名后追加 `-rbd`。
- 原生 DSH 直连测试读取 `BENTO_TEST_DSH_URL`。外部后端参数见[单机运行说明](deploy/local-providers/DEPLOYMENT.md)。文件容量测试的共享磁盘模式需要 macOS 的稀疏磁盘工具，诊断模式使用独占 Docker 资源。
- 物理容量演练使用 BEN-10-01 资源名加 `-capacity` 的节点，命名空间以 `bento-destruction-test-capacity-` 开头。设置 `BENTO_CAPACITY_TEST_IMAGE` 指向已核实的 DSH 镜像。节点内观察器为 `/tmp/${FIXTURE_NAME}-fence`，此处使用未追加容量后缀的场景名。
- [恢复演练](scripts/recovery/fixtures.mjs)用 `BENTO_RECOVERY_FIXTURE` 选择计划切换 `planned`、受控介质 `managed`、外部挂载 `retention` 或两组独立的源库丢失演练 `source-loss`、`source-loss-replay`。按场景名生成资源名，沙盒节点追加 `-sandbox`。指定独占的 `BENTO_RECOVERY_SUBNET`（形如 `x.y.z.0/28`）和回环 `BENTO_RECOVERY_PORT`。`BENTO_RECOVERY_DOMAIN` 默认使用资源名加 `.test`。浏览器默认使用 Playwright 配套 Chromium，可用 `BENTO_RECOVERY_BROWSER` 指定可执行文件。
- 在恢复演练主机将 `BENTO_RECOVERY_DOCKER_CONTEXT` 和 `DOCKER_CONTEXT` 设为同一核准上下文。只运行独立日志冒烟时也需指定两者。容器内的外部介质工具使用挂载的 Docker socket。脚本分发时保留 `scripts/recovery` 与 `scripts/acceptance/fixtures/name.mjs` 的相对位置。
- 常驻备份使用 `BENTO_BACKUP_SOURCE=bento-test-<编号>-standing` 和 `BENTO_BACKUP_SOURCE_CONTEXT`。用户级定时器模板以私有工作目录的 systemd 转义路径为实例，目录中放置恢复模块和仅所有者可读的 [backup.env](deploy/kubernetes/acceptance/ben-10-01/backup.env.example)，写入这两项。同步端提供相同的源端参数，另设 `BENTO_BACKUP_CONTAINER=bento-test-<编号>-replica` 及与本机 `DOCKER_CONTEXT` 一致的 `BENTO_BACKUP_DOCKER_CONTEXT`。离线副本初始化也需传入容器名。
- 历史签名清册和切换凭据绑定原环境。用归档版本复核旧证据，当前版本使用全新的证据目录和测试库。不要重命名、覆盖或重新登记历史清册。

## 打包、运行与测试

1. **确定源码版本。** 记录提交和工作区差异。需要跨机传递源码时，按提交打包，例如 `git archive --format=tar.gz --output=/tmp/bento-source.tar.gz HEAD`，再上传到 `ENVIRONMENTS.md` 指定的任务目录。该命令只包含 `HEAD` 的跟踪文件；有需复现的未提交改动时，另记录并传递对应差异。
2. **在目标机器构建和运行。** 在任务目录解包并准备锁定依赖。当前 Go Server 可用 `go -C apps/bento-server build -o /tmp/bento-server .` 生成目标机器的二进制，用 `npm run dev` 启动开发入口。任务提供容器构建配置时，按该配置构建镜像并记录镜像 ID 或摘要。按本地环境文件提供运行变量、端口与依赖。
3. **按交付物选择服务器更新方式。**
    - **本地 Docker 构建镜像 → 上传镜像 → 服务器调试。** 使用项目的镜像构建入口按服务器 OS 和架构构建，使用包含提交标识的镜像标签和明确的目标平台。用 `docker save -o <镜像归档> <镜像标签>` 导出，经 SSH 上传，再在目标 Docker context 用 `docker load -i <镜像归档>` 导入。核对远端镜像 ID 和平台后，用该镜像重建任务容器并查看启动日志。镜像归档是离线交付物，服务器导入这份镜像不需要访问镜像仓库。
    - **本地构建软件包 → 更新服务器容器 → 服务器调试。** 从同一提交构建与目标容器 OS、架构和运行库兼容的软件包，例如 Bento Server 的 Linux 可执行文件。上传带提交标识的产物并校验内容，使用项目支持的更新入口放入专用调试容器；可通过挂载载荷并重建该容器，或在停机后更新载荷再启动。确认运行进程确实加载了新产物，记录其校验值及所用基础镜像。保留上一版本产物和启动配置，供回退与复验。
4. **按验证目标选命令。** 仓库基础检查使用 `npm run check`；Go 场景使用 `go -C apps/bento-server test ./...`，整机 HTTP 与浏览器测试位于 `./internal/server`，配置测试位于 `./internal/config`；需要单独复现时在对应包中用 `-run` 指定 testcase。输出 `[no test files]` 时只说明该包本次没有 testcase。联调则在配置好的目标环境按需求编号和 Readiness 清单执行，分别记录业务结果和覆盖范围。
5. **留下复现记录。** 记录实际命令、提交或差异、运行环境、配置引用、二进制或镜像标识、用例与结果。复验时使用同一版本与配置，或注明变化及重新验证的范围。

## 共享 Gateway 与硬限额卷复验

三个需求共用[文件容量验收入口](scripts/acceptance/ben-file-capacity.mjs)。用 `--shared` 一次执行全部场景。卷满、清理、重试和重挂复用同一对磁盘，日志按需求编号标记各阶段。设置 `BENTO_TEST_DSH_IMAGE` 后，`--direct` 和 `--gateway <gateway.test>` 分别用于原生直连和每容器独立代理诊断，两者均不计为共享入口验收。

- BEN-05-06：原生 DSH 操作透传；Workspace 达到实际存储边界后，失败不能显示为成功；删除占用后重试成功，既有文件内容和 SHA-256 不变。
- BEN-11-01：两成员并发操作。一名成员耗尽其 Workspace 资源时收到可辨认失败；另一名成员正常完成文件操作；释放资源后原成员额度按实际清理恢复。
- BEN-12-03：在 DSH 原生支持范围内，分别执行上传和下载的大文件边界与并发用例；记录字节数、摘要、完成/失败结果、对照成员完成率、资源峰值及传输结束后的资源回落。代理不分流、不改写文件语义。

在仓库根目录运行。需要 macOS arm64、Docker Desktop 中已有 postgres:17、Go 1.25.3 和 Playwright 1.66.0 对应的 Chromium headless shell 1259。临时工具链和缓存放在独立目录，不改变仓库锁文件。测试完成后清除临时目录。

```sh
tools=$(mktemp -d)
npm install --prefix "$tools/runtime" --cache "$tools/cache" --no-audit --no-fund node@24.19.0
export PATH="$tools/runtime/node_modules/.bin:$tools/node_modules/.bin:$PATH"
npm install --prefix "$tools" --cache "$tools/cache" --no-audit --no-fund playwright-core@1.66.0 @deepseek-ai/dsh@0.2.2-rc.5
export BENTO_TEST_PLAYWRIGHT_MODULE="$tools/node_modules/playwright-core/index.mjs"
node scripts/acceptance/ben-file-capacity.mjs --shared
```

按运行编号保存脱敏输出中的 `rssTrace` 和 `memory`，核对本轮临时容器、磁盘与挂载点均已释放。采样口径见[共享入口内存实测](docs/40-readiness/evidence/BEN-05-05-NATIVE-DSH-FILES-VERIFICATION.md#共享入口内存实测)。
