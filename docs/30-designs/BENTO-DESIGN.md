# Bento 整体设计

状态为设计草案。产品承诺与验收以 [Bento 平台需求](../10-requirements/BENTO-REQUIREMENTS.md) 为准。当前仓库已具备 Go 启动骨架和基础 CI，本文描述待验证的 MVP 与生产部署方案。

## 目标与范围

Bento 为登录用户分配独立的 Agent 环境，并通过浏览器交付环境内的原生 DSH Web。用户可以查看自己的环境、打开应用、停止和重新打开环境，以及显式释放环境。

首个后端采用 Kubernetes。第二个后端用 E2B 验证控制面和 Gateway 能否通过同一套 Provider 接口工作。OpenShell 作为第三个后端，验证同一套 Provider 契约能否接入经独立网关和私有隧道提供服务的沙盒。DSH 管理自身的 Session、任务和执行结果，Bento 管理身份、环境归属、访问授权和环境生命周期。旧 Bento 的执行账本、Temporal 和 Worker 协议留待平台需要承诺任务恢复或接管时独立评估。

## 生产部署架构

三种部署共用 Bento 的高可用入口、跨节点服务副本、OIDC 和平台状态数据库。部署时按启用的 Provider 配置连接与凭据，并分别验收。

### Kubernetes 沙盒部署

```mermaid
flowchart LR
    Browser["用户浏览器"] --> Ingress["高可用入口"]
    Ingress --> Bento
    subgraph Platform["Bento 平台集群"]
        Bento["Bento 服务跨节点多副本"]
        State["高可用平台状态数据库"]
        Bento --> State
    end
    Bento -->|"登录与令牌校验"| OIDC["OIDC 服务"]
    subgraph Runtime["Kubernetes 沙盒集群"]
        KubeAPI["高可用 Kubernetes API"]
        Controller["Sandbox 控制器"]
        Entry["沙盒私有服务入口"]
        DSH["各 Workspace 独立的 DSH 沙盒"]
        Volume["跨节点复制的 Workspace 存储"]
        KubeAPI --> Controller
        Controller --> DSH
        Entry --> DSH
        DSH ---|"PVC 挂载到 /workspace"| Volume
    end
    Bento -->|"生命周期 API"| KubeAPI
    Bento -->|"DSH Web 流量"| Entry
```

Bento 使用受限服务身份调用 Kubernetes API 管理 SandboxClaim，通过私有服务入口访问原生 DSH Web。Workspace 由独立 PVC 保存，沙盒启动时挂载到 `/workspace`。验收覆盖两条跨集群路径、节点故障后的卷挂载，以及旧写入端隔离。

### E2B 沙盒部署

```mermaid
flowchart LR
    User["浏览器"] --> Ingress["Bento 高可用入口"]
    Ingress --> Bento["Bento 平台集群"]
    Bento --> DB["平台状态数据库"]
    Bento -->|"分配、查询、释放"| API["E2B 管理 API"]
    Bento -->|"通过后端服务入口代理"| Endpoint["E2B 沙盒应用入口"]
    subgraph Runtime["E2B 托管运行环境"]
        DSH["DSH 模板与沙盒实例"]
    end
    API --> DSH
    Endpoint --> DSH
```

E2B adapter 管理模板版本、实例引用和应用入口。Bento 保存 Workspace 绑定并统一授权。先验证释放计算后可恢复原 Workspace 和 DSH 持久数据，再确定持久化接法。验收覆盖托管入口故障、创建结果对账，以及通过新实例读回已保存文件。部署范围以供应方能力和实测恢复语义为准。

### OpenShell 沙盒部署

```mermaid
flowchart LR
    User["浏览器"] --> Ingress["Bento 高可用入口"]
    Ingress --> Bento["Bento 平台集群"]
    Bento --> DB["平台状态数据库"]
    Bento -->|"沙盒管理与状态查询"| Gateway
    Bento -->|"私有 TCP 转发"| Gateway
    subgraph Runtime["OpenShell 部署"]
        Gateway["OpenShell Gateway 服务"]
        State["Gateway 状态存储"]
        DSH["按模板与策略运行的 DSH 沙盒"]
        Gateway --> State
        Gateway --> DSH
    end
```

OpenShell adapter 使用平台侧服务身份访问 OpenShell Gateway，浏览器经 Bento Gateway 访问 DSH Web。Bento 保存 Gateway 标识和沙盒引用。Workspace 的存储接法由选定的 OpenShell 版本与运行环境决定，验收验证释放计算后原文件与 DSH 持久数据均可恢复。生产启用前验证 OpenShell Gateway 与其状态存储的故障切换，确认健康的 Bento 副本能重新建立指向原沙盒的转发。

## 软件架构图

```mermaid
flowchart LR
    subgraph Bento["部署模块：Bento 服务，同一 Go 可执行文件"]
        Portal["门户与环境 API"]
        Auth["OIDC 会话与授权"]
        Proxy["Go Gateway 反向代理"]
        Control["环境与 Workspace 控制面"]
        Reconcile["生命周期对账"]
        Repo["状态仓储接口"]
        Contract["SandboxProvider 接口"]
        K8s["Kubernetes adapter"]
        E2B["E2B adapter"]
        OS["OpenShell adapter"]
        Portal --> Auth
        Portal --> Control
        Proxy --> Auth
        Proxy --> Control
        Proxy -->|"DialService"| Contract
        Control --> Repo
        Auth --> Repo
        Reconcile --> Repo
        Reconcile -->|"Ensure / Inspect / Release"| Contract
        Contract -.-> K8s
        Contract -.-> E2B
        Contract -.-> OS
    end
    Repo --> DB["部署模块：平台状态数据库"]
    K8s --> KR["部署模块：Kubernetes 沙盒"]
    E2B --> ER["部署模块：E2B 沙盒"]
    OS --> OR["部署模块：OpenShell 沙盒"]
    subgraph Image["部署模块：DSH 沙盒镜像"]
        Launch["启动入口确认 Workspace 可用"]
        Web["原生 DSH Web"]
        Launch --> Web
        Web --> WS["/workspace"]
    end
```

三个后端按各自能力运行 DSH 沙盒镜像或同等的模板。数据库保存平台记录和 Workspace 绑定。DSH 通过 `/workspace` 读写工作文件。

| 组件             | 职责                                                                                                                               |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| 门户             | 登录、展示用户可访问的环境与实际状态、发起生命周期操作、打开 DSH Web                                                               |
| Go Gateway       | 维护登录会话，根据环境 ID 和服务名授权并转发 HTTP、SSE 和 WebSocket                                                                |
| 环境控制面       | 生成环境 ID，校验归属，持久化分配绑定和操作结果，核对后端实际状态                                                                  |
| Provider adapter | 将平台操作映射到后端实例与服务，并报告实际状态、能力和存储语义                                                                     |
| Workspace 存储   | Kubernetes 环境通过 PVC 将独立于沙盒生命周期的 Workspace 挂载到 `/workspace`。重建沙盒前核对卷绑定和写入权，再挂载同一份文件系统。 |
| 沙盒内应用       | 由镜像入口启动 DSH Web、暴露就绪探测、维护应用自身的数据和执行状态                                                                 |

首版建议 Gateway、门户 API 和环境控制面共享一个 Go 可执行文件，按职责划分 Go 包。生产环境将该可执行文件部署为跨节点的多个副本。控制面及 Gateway 依赖 Go 接口，adapter 在启动入口装配。每个环境在创建时绑定 Provider 与模板版本，后续操作使用持久化绑定。

## 工程边界与目录

平台服务的内部实现与调用分别见 [Bento Server 设计](BENTO-SERVER-DESIGN.md) 和 [Bento Server 接口](../20-interfaces/BENTO-SERVER-INTERFACE.md)。

采用多工程目录，按可独立构建、测试或发布的交付物划分。MVP 的平台侧仍交付一个 Go 服务，门户、Gateway、环境控制面和 Kubernetes adapter 是该服务内的包。沙盒侧复用上游 DSH Web，在需要时交付运行模板或镜像。后续工程按实际交付需求加入。

| 职责           | 目录                          | 语言与交付                                                                                                                       |
| -------------- | ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| Bento 平台服务 | `apps/bento-server/`          | Go。一个服务入口，包含门户、OIDC、Gateway、Workspace、生命周期对账和 Provider adapter。三个 adapter 先作为同一 Go 工程的内部包。 |
| DSH 沙盒运行包 | `runtimes/dsh/`               | Dockerfile、YAML 和 Node.js 脚本。固定上游 DSH 版本，维护启动配置和镜像。                                                        |
| DSH Web 扩展   | `packages/dsh-web-extension/` | TypeScript。仅在固定版本的官方配置和现成插件不足以支持默认 Workspace 或 PDF 落盘时建立。通过 DSH 插件入口发布。                  |
| 集群部署       | `deploy/`                     | YAML 与必要的 Node.js 脚本，按平台、Provider 和验收环境组织。                                                                    |

Bento Server 的唯一 Go 入口位于 `apps/bento-server/main.go`，Go 模块声明与启动入口一起维护在该工程目录。可从仓库根目录运行 `npm run dev`，或在工程目录运行 `go run .`。仓库级检查和开发脚本放在 `scripts/`。新增 Go 工程时按各自的依赖与发布边界声明模块。

新增独立 Web 门户或服务时，放在 `apps/<职责>/`，由工程目录持有自己的构建入口和依赖。出现真实跨工程复用后，再把共享代码放到 `packages/`。项目以语言工具链和部署契约各自管理版本。统一的仓库检查入口运行相应工程的检查。

## 集群部署与故障切换

生产部署必须在任一单实例或单节点故障时保持入口可用，并能恢复未完成的生命周期操作。单副本配置仅用于本地开发。需要容忍的故障域及恢复时间在部署设计中确定，由实际故障演练验收。

| 部署部分          | 约束                                                                                                                                                                                                                                       |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 入口与 Bento 副本 | 高可用负载均衡将请求分发到不同节点的就绪副本。所有副本可独立处理登录回调、授权、环境 API 和代理请求。滚动升级先停止向退出副本分配新连接，再排空现有连接。                                                                                  |
| 会话与存储        | 登录会话、一次性凭据的消费状态、环境绑定、授权及操作记录能在任意副本读取。持久化存储支持自动故障切换。写入确认必须满足持久化要求。数据库故障期间，生命周期变更返回可重试结果，授权无法确认的请求拒绝访问。                                 |
| 生命周期协调      | 通过共享存储以事务约束每环境的未决操作，并用有期限的执行权和版本校验保护结果写入。副本退出后由其他副本接手，先核对 Provider 的实际状态。执行权过期时，后端请求仍可能完成，接手方继续用原分配键对账。                                       |
| 长连接与隧道      | SSE 和 WebSocket 可以在故障时断开。客户端重连后由健康副本重新授权并连接原环境和服务。OpenShell 转发可由健康副本按绑定重建。撤权、停止或释放必须通知所有代理副本关闭相关连接，并通过有界的授权复核处理通知丢失。                            |
| 上游服务与应用    | 依赖的 OIDC、DNS、入口、存储和 Provider 管理入口均需要验证故障切换。OpenShell Gateway 及其依赖存储纳入验收。每个生产环境还需验证沙盒节点故障后能按照已声明的存储与恢复语义重新开放 DSH Web。无法满足故障切换要求的部署组合仅用于开发验证。 |

## 身份与 Web 路由

1. 门户通过 OIDC Authorization Code Flow 和 PKCE 登录。服务端验证 issuer、audience、签名、有效期、state 和 nonce，用 issuer 与 subject 标识用户。用户与环境的归属由平台持久化。
2. 门户使用平台域名及路径，例如 `/environments/{id}`。原生 DSH Web 优先使用独立环境子域名，例如 `<environment-id>.apps.example.com`，以保留应用的根路径、静态资源和长连接语义。子域名方案需要验证 DNS、TLS 和浏览器登录衔接。只有 DSH 的资源路径、跳转、Cookie 和长连接都能正确使用路径前缀时，才考虑以路径交付 DSH Web。
3. Gateway 从受信路由解析环境 ID，校验用户对该环境的访问权限，从控制面读取绑定，再通过 adapter 连接模板中允许的服务。环境 ID 和服务名只用于平台查询，目标主机和端口由 adapter 根据已验证绑定解析。
4. 门户与环境之间的凭据兑换、DSH 启动认证及 Cookie 边界见 [Server 门户与环境入口](../20-interfaces/BENTO-SERVER-INTERFACE.md#门户与环境入口)。

## Provider 契约

Provider 将平台的环境操作和应用连接映射到各后端。[Bento Server 接口](../20-interfaces/BENTO-SERVER-INTERFACE.md#provider-调用边界)维护进程内 Go 调用契约。

生产后端必须支持释放计算后重开同一 Workspace，并保留原文件与 DSH 持久数据。停止可按后端能力实现为保留数据并释放计算。挂起和原进程恢复属于可选能力，由 adapter 声明并经验证后展示。环境释放与 Workspace 销毁分别授权。

Kubernetes adapter 的候选方案是通过 SandboxClaim 绑定实例，通过集群内 Service 连接 DSH Web。先验证环境、Service 与存储之间的归属，以及重启后原卷是否仍可用。E2B adapter 使用模板、实例引用和后端服务连接机制，并用实测补齐停止、恢复和保留能力。各后端按实测报告各自的保留语义。

### OpenShell adapter

- `Ensure` 和 `Inspect` 通过 OpenShell Gateway 管理沙盒。模板固定 DSH 镜像、启动命令、服务端口与 OpenShell 策略。持久化 Gateway 标识和沙盒引用，用平台分配键生成稳定的沙盒名称。创建结果不明时先按原绑定查询并核对归属，归属无法确认时保留待确认状态。
- `DialService` 使用 OpenShell 的私有 TCP 转发连接模板声明的 DSH Web 端口。浏览器统一经过 Bento Gateway。adapter 管理转发、关闭和重连。隧道断开时重新连接已绑定沙盒，应用就绪状态通过实际探测确认。 [OpenShell 沙盒与端口转发](https://docs.nvidia.com/openshell/latest/sandboxes/manage-sandboxes.html)
- `Release` 先撤销路由并关闭转发，再删除已绑定的沙盒。确认后端删除后才将环境标为已释放。停止、重开和数据保留能力在固定版本与部署环境中验证，再对门户开放。
- 实现前确定 OpenShell 版本、Gateway 服务身份和客户端接入方式。共享 Gateway 场景必须验证实例归属，确保请求只能影响绑定的沙盒。

## 状态与失败恢复

环境记录持久化环境 ID、拥有者、Provider、模板版本、分配键、实例引用及最后观测状态。Workspace 记录独立保存拥有者、后端存储绑定、写入权状态和销毁状态。生命周期操作单独记录操作 ID、幂等键、目标状态和结果。同一 Workspace 的冲突生命周期操作串行处理，包含计算释放、重开与数据销毁。

- 创建先持久化分配键，再调用 Provider。请求超时或平台重启后，使用原分配键对账。只有确认原请求未创建实例，或 Provider 能保证按同一键安全重试时，才重新发起分配。
- 环境状态以观察结果推进。实例存在且目标服务就绪后进入可用状态。收到停止或释放请求后先收回路由，再观察后端是否真正完成。
- Provider 不可达、超时或返回歧义时，将操作置为待确认并保留绑定。恢复后对账原实例。平台重启时继续未决操作，避免重复分配和遗留资源。
- Gateway 根据环境授权和可用状态提供连接。DSH 的就绪探测说明服务可以接收请求。任务是否完成、Session 是否可继续，依赖 DSH 提供的实际状态。

## Workspace 销毁

对应 [BEN-10](../10-requirements/BENTO-REQUIREMENTS.md#ben-10-workspace-销毁)。使用现有控制面、状态存储和操作记录执行。计算释放与数据销毁使用独立操作。

1. 授权运营人员确认目标 Workspace、所属用户、数据范围及备份保留规则。控制面核对原绑定，在同一事务内登记销毁操作并锁定 Workspace。授权或绑定校验失败时拒绝受理，保留原状态。
2. Gateway 拒绝新访问并关闭已有连接。控制面停止或释放计算，核对旧实例已失去写入权。等待期间拒绝重开与取回。无法确认写入权时保持锁定并继续对账。
3. 按锁定时记录的存储绑定，处置 Workspace 文件及所属 DSH 会话历史、附件和配置。存储身份变化时停止并重新确认。超时或部分完成时继续核对原操作与原对象。
4. 所有目标在线数据确认删除后记录在线销毁完成。在线容量按实际回收情况更新。备份保留和到期单独记录。留存脱敏销毁记录供恢复时核对，重新准入不会解锁原 Workspace。

MVP 在 Kubernetes 双集群上用运营入口跑通正常销毁，确认旧写入权已回收后删除。生产前另验收活动写入冲突、删除回执丢失、备份保留、恢复防护和各后端的实际删除结果。

## 备份与恢复开放条件

对应 [BEN-11](../10-requirements/BENTO-REQUIREMENTS.md#ben-11-生产运行与恢复)。备份覆盖平台状态与 Workspace 持久数据，包含 DSH 自行加载所需的持久数据。备份记录其恢复点和对应存储绑定。

1. 在隔离环境恢复平台状态和数据，核对 Workspace 归属、存储绑定及恢复点。恢复出的路由保持关闭。
2. 从独立于待还原快照的可信记录核对备份之后的撤权和销毁。恢复出的旧登录会话不能直接使用。应用最新授权与销毁锁定，核对仍在运行的沙盒、未决操作和旧写入权。
3. 仅开放归属、授权、销毁状态和写入权均已确认的 Workspace。可信记录缺失、覆盖区间无法确认或绑定不一致时，受影响 Workspace 继续锁定，由运营人员处置。
4. 生产演练先备份，再撤权或销毁，然后还原旧备份，验证旧权限和已销毁数据未重新开放。另验证可信记录不可用时保持锁定，以及原文件、数据绑定与恢复结果可追溯。

MVP 通过正常停止和重开验证原数据重新挂载，并保留操作、绑定、授权与销毁记录。生产在目标环境验证备份还原与故障切换。单节点故障和备份还原按需求的不同 RTO/RPO 基线分别验收。单故障的数据确认边界是平台事务的持久化回执和文件保存入口的落盘成功回执。

## 关键业务时序图

图中的 HTTP 状态用于说明候选契约。生命周期操作持久化后返回 `202 Accepted`，客户端凭操作 ID 查询。查询成功使用 `200` 并携带业务状态。认证或授权失败分别返回 `401` 或 `403`，状态暂时无法读取或写入时返回可重试错误。Provider 超时保留原操作，查询继续返回待确认。

### 登录、首次分配和访问

```mermaid
sequenceDiagram
    actor U as 用户浏览器
    participant G as Bento Gateway / 门户
    participant I as OIDC
    participant C as 环境控制面
    participant S as 平台状态存储
    participant P as Provider adapter
    participant D as DSH Web
    U->>G: 发起登录
    G-->>U: 重定向到 OIDC
    U->>I: 完成认证
    I-->>U: 携授权码重定向
    U->>G: 提交登录回调
    G->>I: 兑换授权码
    I-->>G: 返回令牌
    G->>S: 保存已验证身份的登录会话
    S-->>G: 会话写入成功
    G-->>U: 设置会话并重定向到门户
    U->>G: 打开默认 Workspace
    G->>C: 校验归属并登记环境分配
    C->>S: 写入 Workspace 绑定、操作 ID 和分配键
    S-->>C: 事务提交成功
    C-->>G: 返回已受理与操作 ID
    G-->>U: 202 Accepted，返回操作查询入口
    C->>P: Ensure 原分配键
    P-->>C: 返回已受理与实例引用
    C->>P: Inspect 实例与应用就绪状态
    P-->>C: 返回绑定、挂载及应用状态
    C->>S: 提交已验证的实例绑定与完成状态
    S-->>C: 事务提交成功
    loop 直到操作完成或失败
        U->>G: 查询操作状态
        G->>S: 读取当前用户可访问的操作
        S-->>G: 返回状态与结果
        G-->>U: 200，返回操作状态
    end
    U->>G: 成功后重新读取 Workspace 摘要
    G-->>U: 返回 Workspace ID 和当前入口
    U->>G: 申请环境访问凭据
    G-->>U: 返回一次性环境入口
    U->>G: 在环境域名兑换凭据
    G->>D: 经绑定执行 DSH 启动认证
    D-->>G: 返回 DSH Web 会话
    G-->>U: 建立环境会话和 DSH 会话，跳转到根路径
    U->>G: 访问 DSH Web
    G->>S: 校验权限与环境绑定
    S-->>G: 返回已授权绑定
    G->>P: DialService
    P-->>G: 返回到已绑定服务的连接
    G->>D: 经该连接转发 HTTP 请求
    D-->>G: 返回 HTTP 响应或长连接握手
    G-->>U: 转发响应，握手成功后转发应用事件
```

### 上传文档、停止和重新打开

```mermaid
sequenceDiagram
    actor U as 用户浏览器
    participant B as Bento
    participant P as Provider adapter
    participant D as 沙盒内 DSH Web 与导入模块
    participant W as Workspace 持久卷
    U->>B: 经 DSH Web 导入 PDF
    B->>D: Gateway 授权并代理 DSH 请求
    D->>W: 写入 /workspace/资料/合同.pdf
    W-->>D: 文件写入确认或错误
    D-->>B: 返回写入结果与文件路径
    B-->>U: 成功时返回路径，失败时返回错误
    U->>B: 停止环境
    B-->>U: 操作落库后返回 202 与操作 ID
    Note over B: 撤销路由并关闭已有连接
    B->>P: 请求停止计算并保留 Workspace
    P-->>B: 返回停止请求已受理
    B->>P: 查询停止状态及旧写入权
    P-->>B: 确认停止及旧实例已失去写入权
    U->>B: 查询停止操作
    B-->>U: 200，返回已停止
    U->>B: 再次打开 Workspace
    B-->>U: 操作落库后返回 202 与操作 ID
    B->>P: 按原 Workspace 绑定恢复或新建沙盒
    P-->>B: 返回已受理与实例引用
    B->>P: 检查挂载和 DSH Web 就绪
    P-->>B: 确认原持久卷已挂载且服务就绪
    U->>B: 查询重开操作
    B-->>U: 200，返回可用入口
    U->>B: 在新会话中打开原文件
    B->>D: 转发已授权的读取请求
    D->>W: 读取 /workspace/资料/合同.pdf
    W-->>D: 返回原文件或读取错误
    D-->>B: 返回文件响应
    B-->>U: 转发读取结果
```

导入由沙盒内 DSH Web 能力或插件处理，并写入原 Workspace。Bento 提供授权代理、持久数据绑定和重挂载。DSH 自行加载会话与配置。

### 创建超时与副本接手

```mermaid
sequenceDiagram
    participant A as Bento 副本 A
    participant S as 平台状态存储
    participant P as Provider adapter
    participant B as Bento 副本 B
    actor U as 用户浏览器
    U->>A: 申请环境
    A->>S: 记录未决操作与分配键
    S-->>A: 返回已提交的操作 ID
    A-->>U: 202 Accepted，返回操作 ID
    A->>P: Ensure 原分配键
    Note over A,P: 响应期限内未收到结果，或副本退出
    B->>S: 取得执行权并读取原分配
    S-->>B: 返回操作版本和分配键
    B->>P: Inspect 原分配键
    alt 已找到并核对原实例
        P-->>B: 返回可验证的实例绑定
        B->>S: 提交原实例绑定与观测状态
        S-->>B: 事务提交成功
    else 后端确认可安全重试
        P-->>B: 返回可安全重试的依据
        B->>P: 使用同一分配键再次 Ensure
        P-->>B: 返回受理结果，继续检查就绪
        B->>S: 保存受理结果和当前状态
        S-->>B: 事务提交成功
    else 结果仍不明确
        P-->>B: 返回未知或后端不可达
        B->>S: 保存待确认状态
        S-->>B: 事务提交成功
    end
    U->>B: 查询原操作 ID
    B->>S: 读取最新操作状态
    S-->>B: 返回观测结果
    B-->>U: 200，待确认时附下次查询提示
```

## MVP 测试部署图 · Kubernetes 双集群

MVP 使用一套 Bento 平台 Kubernetes 集群和一套沙盒 Kubernetes 集群，采用 Kubernetes adapter。Bento 通过真实集群边界的管理 API 和私有 Web 路径访问沙盒。部署使用真实 OIDC、持久状态和 Workspace 卷。多副本与故障切换能力按生产门槛验收。E2B 和 OpenShell 单独验收。

```mermaid
flowchart LR
    Test["测试浏览器"] --> Ingress
    OIDC["测试 OIDC"] --- Bento
    subgraph A["集群 A：Bento 平台测试集群"]
        Ingress["测试域名与入口"]
        Bento["Bento 服务"]
        DB["测试状态数据库"]
        Ingress --> Bento
        Bento --> DB
    end
    subgraph B["集群 B：Kubernetes 沙盒测试集群"]
        API["Kubernetes API"]
        Ctrl["Sandbox 控制器"]
        Route["私有 DSH Web 入口"]
        Runtime["两个用户的独立 DSH 沙盒"]
        Storage["持久存储，每个 Workspace 一个 PVC"]
        API --> Ctrl
        Ctrl --> Runtime
        Route --> Runtime
        Runtime --- Storage
    end
    Bento -->|"受限服务身份访问生命周期 API"| API
    Bento -->|"私网连接 DSH Web"| Route
```

MVP 测试覆盖两用户的独立环境、真实浏览器登录和 DSH 交互，以及上传 PDF 后正常停止、重开并读回原文件。平台副本接手、沙盒节点和存储节点失效后的挂载进入生产前故障演练。测试 OIDC 如果只有一个实例，本轮仅验证登录流程，生产验收仍须独立验证身份服务切换。

## 交付与后端准入

MVP 使用 Kubernetes 双集群，按 [MVP 验收](../10-requirements/BENTO-REQUIREMENTS.md#mvp-验收)完成 OIDC、双用户隔离、PDF 导入与原路径复用、计算停止及释放后重开、正常退出、取回和销毁。MVP 保留可沿用的资源绑定和操作记录。故障注入、异常对账和恢复目标随生产前验收执行。

生产共用跨节点 Bento 副本、高可用入口和状态存储。按 [生产上线验收](../10-requirements/BENTO-REQUIREMENTS.md#生产上线验收)进一步验证依赖切换、备份恢复、容量隔离、升级和运营审计。各后端分别提交释放后重开、文件校验、DSH 持久数据重新挂载、撤权和故障切换证据。某个后端未满足共同门槛时，仅用于开发验证。

| 后端       | 部署与准入核对                                                                                                                   |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------- |
| Kubernetes | 验证释放沙盒后独立 PVC 保留，新沙盒挂载原卷。双集群管理和私有 Web 路径分别演练故障。验证沙盒节点、存储节点失效和旧写入端隔离。   |
| E2B        | 在选定部署配置中验证释放实例后可取得原 Workspace 和 DSH 持久数据，并由新实例加载。单独验证托管管理入口、应用连接和创建超时对账。 |
| OpenShell  | 验证删除沙盒后原数据可供新沙盒挂载。验证 OpenShell Gateway 及其状态存储的故障切换、私有转发重建和撤权后的连接关闭。              |

## 设计落地时确认

- Kubernetes 验证环境、Agent Sandbox 版本、最小 RBAC、入口和持久卷配置。
- 门户及环境域名、TLS 终止位置、OIDC 提供方和 DSH Web 登录衔接。
- DSH Web 导入模块及持久数据路径、平台数据库和备份实现。E2B 和 OpenShell 的持久化接法以准入实测为准。

设计讨论见 [DSH 与 Kubernetes Sandbox 对比会话](codex://threads/01a253ff-8658-7491-8152-77bbefed3711)。
