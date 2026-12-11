# BEN-09-02 同邮箱不同身份验证

场景定义见 [Bento 需求](../../10-requirements/BENTO-REQUIREMENTS.md#ben-09-成员准入与退出)。变更基线为 `50b0fad`（#46）。隔离 PostgreSQL 17 上验证实际 HTTPS、OIDC 回调、运营准入、Workspace 打开和 Gateway 授权。两个测试发行方签发使用相同已验证邮箱的 ID Token。

## 版本与验证条件

保存记录的 [PR #47](https://github.com/thundax-lyp/bento/pull/47) 最终候选为 [`b5870992e7e3`](https://github.com/thundax-lyp/bento/commit/b5870992e7e31c6ecde570c3530993c322c8b136)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 实验步骤

使用专用测试库和可以创建 schema 的数据库账号。测试为每次执行创建隔离 schema，并在测试结束时清理。以下命令从仓库根目录执行。

```sh
cd apps/bento-server
BENTO_AUTH_TEST_DATABASE_URL='<isolated PostgreSQL DSN>' \
  go test -count=2 -v . -run '^TestSameEmailIdentityIsolation$'
```

| 验证步骤                                                     | 核对结果                                                                                                                                                    |
| ------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 运营分别准入同发行方的两个主体，登录后各自打开默认 Workspace | 各自取得不同的成员 ID、会话、Workspace、实例和卷标识。以会话 Cookie 的摘要查数据库，以成员 ID 核对持久准入与 Workspace 绑定。                               |
| 使用相同邮箱的新主体尝试登录、查询、打开和申请访问           | 登录返回 403，后三项返回 401。原浏览器仍能获得原 Workspace 的访问票据。会话、Workspace 和 Provider 分配数没有增加。                                         |
| 已准入成员请求对方的访问票据或尝试运营准入                   | 对方 Workspace 返回 404，运营准入返回 403。所有者仍能取得指向自身 Workspace 的票据。                                                                        |
| 用原配置接收另一发行方声明，或尝试运营准入另一发行方         | 登录返回 401，运营准入返回 400。                                                                                                                            |
| 切换发行方并使用相同主体登录                                 | 旧成员 ID 的冲突目录无法启动。新发行方同主体先被拒绝，单独准入后创建独立会话和 Workspace。旧会话、旧绑定和访问权仍归原成员。                                |
| 从预置目录移除成员并启动新 Server                            | 仅有预置目录准入的身份无法新登录。运营持久准入的成员可正常登录。对移出目录的同一身份显式准入后，成员沿用原 ID 和 Workspace，可签发原 Workspace 的访问票据。 |

测试中的 Provider 隔离了沙盒实例和存储，返回每个 Workspace 独立的实例与卷标识。真实 Provider、目标环境和生产 P03 的备份恢复范围应按 [Kubernetes 生产上线验收](../KUBERNETES-PRODUCTION-CHECKLIST.md) 取证。

现有安装应按 [Server 设计](../../30-designs/BENTO-SERVER-DESIGN.md#成员身份绑定) 的顺序升级并切换发行方。

## 历史验收记录

BEN-09-02 已在本机隔离 PostgreSQL 17 上复验。Bento Server 的真实 HTTPS 路由使用两个测试 OIDC 发行方完成运营准入、签名令牌登录、默认 Workspace 打开和访问票据签发。对照会话、成员映射和 Workspace 绑定记录，核实同发行方不同主体独立分配，未准入身份不产生会话或分配，切换发行方后相同主体仍需独立准入。预置成员 ID 冲突导致启动失败。测试使用可记录分配请求的 Provider 替身。目标环境 P03 的真实卷和恢复演练仍待取证。
