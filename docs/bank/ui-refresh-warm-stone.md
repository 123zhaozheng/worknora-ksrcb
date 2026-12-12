# 界面精调规格 · 暖白石色（v2）

> 三个前端子代理共同遵守。目标：每个页面单独拿出来，都像一个成熟的产品，而不是后台表单。
> 契约、接口、路由、后端都**不改**（`docs/bank/space-sharing-contract.md`、`frontend/src/api/bankSpace.ts` 只读）。

## 1. 基调
- 配色：暖白石色（用户已选定）。黑白灰分层，**彩色只给状态**：待处理琥珀 `--app-status-pending`、危险红 `--app-status-danger`、角标红 `--app-badge`。主操作 = 墨色实心（TDesign primary 已映射为 `#1d1c1a`）。禁止新增任何品牌色、蓝/绿/紫强调、渐变、彩色图标块、emoji。
- 字体：Geist（本地托管，拉丁与数字）+ 系统中文字体栈，已在 `--app-font-family`。数字统计用 `font-variant-numeric: tabular-nums`。标题 600，正文 400，按钮与标签 500。
- 参考产品（截图在 `.selftest/mobbin/<分类>/NN.jpg`，`meta.txt` 里有 app_name 与 mobbin_url）：Linear、Attio、Notion、Vercel、Craft、Dropbox Dash、Microsoft Loop、Confluence。分类目录：home、library、gallery、share、permissions、approvals、members、settings、signup、groups、b_linear、b_attio、b_vercel、b_notion、b_craft、b_linear_settings。

## 2. 令牌（`frontend/src/assets/theme/theme.css`，只读）
- 面：`--app-bg #fbfbfa` 页面，`--app-surface #fff` 卡片，`--app-sidebar` 侧栏，`--app-hover`，`--app-selected`；线：`--app-line`、`--app-line-strong`；字：`--app-ink`、`--app-ink-2`、`--app-ink-3`。
- 阴影：`--app-elev-1/2/3`（卡片静止 / 悬停 / 弹层）。圆角 `--app-radius-*`，字号 `--app-text-*`，间距 `--app-space-*`，时长 `--app-motion-*`，缓动 `--app-ease-out|in-out|spring`。
- 样式守卫（`assets/theme/styleGuard.test.mjs`）禁止字面量字号/圆角/时长、`transition: all`、新增 `!important`。一律用令牌。

## 3. 动效层（已全局提供，直接加 class）
| class | 用途 |
| --- | --- |
| `app-enter` | 页面主体首次加载淡入上移（每页最外层内容块用一次） |
| `app-stagger` + 子项 `style="--i:N"` | 列表/卡片依次入场（只在首次数据到达时） |
| `app-lift` | 可点卡片/行：悬停浮起 1px + 阴影，按下回落 |
| `app-reveal`（放在 `app-lift` 或 `app-reveal-host` 内） | 悬停才出现的行内操作；触屏常显 |
| `app-press` | 自定义按钮按下回弹（TDesign 按钮已全局处理） |
| `app-flash` | 状态改变后一次性高亮（审批通过、保存成功、授权变更） |
| `app-count-bump` | 数字变化时弹一下（侧栏角标、计数） |
| `app-skeleton` | 骨架屏（形状必须与真实内容一致） |
TDesign 全局手感在 `assets/theme/tdesign-overrides.less`（只读）：弹窗 96% 放大淡入、页签指示条滑动、分段控件实体按键感、输入框墨色光晕。
规则：入场只发生一次；悬停/按下 ≤150ms，弹层 200ms；不做视差、轮播、倾斜、自动切换；`prefers-reduced-motion` 下已全部关闭，内容不能因此隐藏。可以用 Vue `<Transition>`/`<TransitionGroup>`（列表增删、tab 内容切换淡入），时长用令牌。

## 4. 共享组件（只读，统一使用）
- `components/bank/AccessLevelTag.vue`：权限级别按「实心程度」区分（仅检索虚线 → 可阅读浅灰底 → 可下载细线框 → 可编辑/管理 墨色实心）。不要再写别的级别样式。
- `components/bank/ShareStateDot.vue`、`SpaceLabel.vue`。

## 5. 版式通则（Taste Skill 的应用版）
- 每页一个明确的主任务和一个主按钮；页头：左标题 + 一句说明，右主操作；工具条在下一行；三者左右对齐同一基线。
- 内容区最大宽 1200px（设置弹窗内 760px），左右留白 `--app-page-pad`。1440 宽下不能出现大片无意义空白，也不能挤成一列小字。
- 卡片：白底 + `--app-line` 细线 + `--app-elev-1`；不嵌套卡片；同层级同圆角（卡片 `--app-radius-xl`，控件 `--app-radius-md`）。
- 列表行 48px，设置行 52px，行间只留细线；行内操作悬停出现（`app-reveal`）。
- 空状态：一个单色线性图标 + 一句话 + 真实存在的下一步按钮；加载用形状一致的骨架屏；错误态有重试。
- 头像：姓名首字 + 依据名字稳定取一个**灰阶**底色（不要彩色）。
- 可访问性：图标按钮有 aria-label/Tooltip；焦点环可见；390 宽下点击区 ≥ 44px，无横向滚动，无重叠。
- 中文文案短、具体、无套话；不要出现英文占位或 lorem。

## 6. 自查工具
- 开发服务器（热更新）已在 `http://127.0.0.1:5199` 运行，代理到真实后端 17861；不要停止或重启它。
- 截图：`node .selftest/taste/shoot.mjs --base http://127.0.0.1:5199 --wait 3000 --as admin|dept|staff|anon --widths 1440,390 --out .selftest/taste/<你的目录> 名称=/路径 ...`（路径含 `?` 时整段加双引号）。输出 JSON 含 `overflowX`。
  - admin = 系统管理员（零售信贷部）；dept = 零售信贷部管理员；staff = 研发与科技部普通员工。账号信息在 `.selftest/review-accounts.json`，**不要打印密码**。
  - 测试数据：个人库「信贷制度汇编」（admin，kb `bf3d85b5-2a54-4189-93dd-c1544a8213d8`，已授权 staff 可阅读、王佳可编辑、风险合规组仅检索）、「客户经理话术」（admin，部门共享审批中）；部门库 4 个；广场已发布「反洗钱合规指引」「数据安全规范」，「信息科技运维手册」待广场审批；待审批注册 2 条；用户组「风险合规组」「季度汇报小组」。
- 看图：Quick 的图片工具读不到设备文件。用 Serena 读出 PNG 并缩小转 base64 作为单元格返回值（PIL 可用），再在 run_python 里从工具输出文件解码保存到你的 workspace，然后 file_read_image 查看。改前截图在 `.selftest/taste/before/*_1440.png`。
- 每页至少两轮：改 → 截图 1440 + 390 → 看图挑问题 → 再改。
