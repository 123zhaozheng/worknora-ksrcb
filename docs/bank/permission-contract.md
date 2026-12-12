# 权限契约（已替换）

旧的「受控库 / 策略 JSON / 部门读者 / 已登记读者 / 发布审阅」权限模型已在迁移
`000146_bank_spaces`（PostgreSQL）与 `000062_bank_spaces`（SQLite）中整体退役。

现行契约见 [space-sharing-contract.md](space-sharing-contract.md)：三层知识空间（个人 / 部门 / 共享广场）、
访问级别（仅检索 / 可阅读 / 可下载 / 可编辑 / 管理）、授权主体（用户 / 用户组 / 部门 / 广场）、
审批路由与超时转交，以及后端权限落点（原生共享解析装饰器、共享库枚举、原文级别闸门）。

后端实现位于 `internal/bankspace`。
