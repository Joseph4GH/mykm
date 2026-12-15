# 相对 Tencent/WeKnora 的定制说明

## 品牌
- 产品名：RDKM（2026-11-22 由 WeKnora 改名）
- Logo / Favicon 路径：
  - 界面字标（浅色）：`frontend/src/assets/img/rdkm-logo.png`
  - 界面字标（深色）：`frontend/src/assets/img/rdkm-logo-dark.png`
  - 站点图标：`frontend/public/favicon.ico`、`frontend/public/apple-touch-icon.png`
  - 桌面端应用图标：`cmd/desktop/build/appicon.png`
  - 文档 / README 用图：`docs/images/logo.png`
- Logo 设计：方案“知识晶格”——三层菱形知识层叠 + 金色核心；深藏青 `#14243F`、金 `#C08B2D`（深色版文字 `#F4F6FA`、金 `#D8A343`）。深色模式通过切换 `rdkm-logo-dark.png` 实现，不再用 invert 滤镜。
- UI 设计语言：参考 ss.honeywell.com（Honeywell Forge UI）——主色 `#EE3124`、品牌渐变 `#EE3124 → #EE4983`、近直角（1–2px）、1px 描边优先、中性灰阶 `#202020/#606060/#a0a0a0`、字体 Honeywell Sans（缺字时回退 Helvetica/Arial）。主题令牌集中在 `frontend/src/assets/theme/honeywell.less`（在 `theme.css` 之后引入）。
- 导航：侧栏用户菜单已移除 GitHub 与「帮助与文档」入口（登录页顶部 GitHub 入口同样移除）。
- 默认语言 / 文案策略：（待填写）

## 部署与环境
- 目标部署方式：Docker Compose / Helm / Lite 单二进制 / 其他
- 关键 .env 覆盖项：（如注册模式、SYSTEM_AES_KEY、模型厂商 API）
- 是否启用可选 Profile：neo4j / minio / langfuse / searxng 等

## Honeywell（Atlassian）集成
- 入口：设置 → 企业集成 → Honeywell 集成（`?section=honeywell`，Admin+ 可见）。
- 连接方式：填写 Atlassian 站点地址（默认 `https://honeywell.atlassian.net`）+ 个人访问令牌（PAT）。Cloud 站点按「邮箱 + API Token」Basic 认证，只填 PAT 时按 Bearer 令牌认证（Data Center / 带作用域令牌）。
- 抓取能力：
  - Confluence：选择空间或具体页面，页面正文转 Markdown 进入知识库（复用既有 Confluence 连接器，Cloud 模式）。
  - Jira 需求：抓取指定项目（Space/Project）的 Epic、Story 等需求事项。
  - Jira 缺陷：抓取指定项目的 Defect、Bug 等缺陷事项。
- 新增后端连接器 `internal/datasource/connector/jira`（类型 `jira`）：项目列举、JQL 分页检索（Cloud 用 `/search/jql` 令牌分页，Data Center 回退 `/search` 的 startAt 分页）、ADF → Markdown 渲染（段落/标题/列表/代码块/表格/面板/任务列表/内联标记）、评论可选抓取、增量同步游标（按项目记录更新时间）。
- 生成文档：每一项 Jira 事项输出为 `<KEY> <概要>.md`，包含事项信息表、描述、环境、关联事项、可选评论；metadata 写入 `channel=jira`、项目、类型、状态、`issue_kind`（requirement/defect）等，便于知识库按来源筛选。
- 抓取参数：数据源「内容类型」（需求/缺陷/全部）、附加 JQL 过滤、是否抓取评论；默认需求类型 Epic/Story/Requirement，缺陷类型 Defect/Bug。
- 同步进度：非流式连接器（Jira 等）在拉取完成后把总数写入同步日志，并在写入阶段每 2 秒回写 新增/更新/失败 计数；设置页每 2.5 秒轮询一次，展示「已处理 x/N · 用时」，结束后自动停止。
- 已知坑位与修正：① 关闭「编辑」抽屉时父组件先清空 dataSource，子组件会把已保存的同步源当成草稿删除（已改为按打开时的会话模式判断，并加保存标记兜底）；② 附加 JQL 里重复写 `project = …` 会与所选项目取交集导致 0 条（已在前端拦截并提示，项目列表也增加了 Key/名称过滤）。

## 我改过的文件
| 文件/目录 | 改了什么 | 日期 |
|-----------|----------|------|
| frontend/index.html、embed.html | 页面标题与 meta description 改为 RDKM | 2026-11-22 |
| frontend/src/i18n/locales/** | 6 个语言包的界面文案品牌名改为 RDKM | 2026-11-22 |
| config/builtin_agents.yaml、config/prompt_templates/** | 内置助手名称与系统提示词品牌名改为 RDKM | 2026-11-22 |
| cmd/desktop/wails.json、cmd/desktop/main.go | 桌面端应用名/窗口标题/关于对话框改为 RDKM | 2026-11-22 |
| cmd/server/main.go、cli/cmd/root.go | Swagger 标题与 CLI 帮助文案改为 RDKM | 2026-11-22 |
| internal/**（工具描述、日志目录名、MCP 客户端名、飞书卡片标题等） | 用户可见品牌文案改为 RDKM（Go 包路径、存储键、协议头保持不变） | 2026-11-22 |
| frontend/src/assets/img/rdkm-logo*.png、frontend/public/favicon.ico、apple-touch-icon.png、cmd/desktop/build/appicon.png、docs/images/logo.png | 替换为新 Logo（知识晶格方案） | 2026-11-22 |
| frontend/src/components/menu.vue、views/auth/Login.vue | Logo 指向新素材；深色模式改为切换专用深色版，去掉 invert 滤镜 | 2026-11-22 |
| frontend/index.html、embed.html | favicon / apple-touch-icon 改为 `%BASE_URL%` 绝对路径（原 `./public/...` 在生产构建下会 404） | 2026-11-22 |
| frontend/src/assets/theme/honeywell.less | 新增 Honeywell 设计令牌与组件覆写（品牌红、直角、描边、字体、侧栏选中红条） | 2026-11-22 |
| frontend/src/views/auth/Login.vue | 登录页改为 Honeywell 风格：白/浅灰分栏、红色顶栏、方形卡片；移除 GitHub 入口 | 2026-11-22 |
| frontend/src/components/UserMenu.vue | 用户菜单移除 GitHub 与「帮助与文档」两项 | 2026-11-22 |
| frontend/src/views/auth/Login.vue | 移除登录页顶部「官方网站」外链（logo 标题改为 RDKM） | 2026-11-22 |
| frontend/src/views/settings/Settings.vue | 设置侧栏移除「RDKM Cloud」入口（含自定义 W 图标）；页面仍保留深链，供模型编辑器跳转配置凭据 | 2026-11-22 |
| frontend/src/views/settings/TenantMembers.vue | 移除「了解 RBAC」外链与未使用的 docsUrl 引入 | 2026-11-22 |
| frontend/src/assets/img/*-green.svg、screenshot-1..4.svg、SpaceAvatar.vue 等 | 品牌绿图标/插画改为品牌红；插画内嵌的 WeKnora 文案改为 RDKM | 2026-11-22 |
| README/README_CN/JA/KO、website-docs/**、docs/**、mcp-server/**、helm/**、Formula/**、packages/**、.github/**、frontend/**、cmd/** 等 | 仓库地址引用由 `https://github.com/Tencent/WeKnora.git` 改为 `https://github.com/Joseph4GH/mykm.git`（含 API/badge/raw/issue 链接与 `cd mykm` 克隆后目录名）；Go module 路径 `github.com/Tencent/WeKnora` 保持不变，避免大范围导入重写 | 2026-11-23 |
| internal/datasource/connector/jira/** | 新增 Jira 连接器（Cloud/Data Center），支持项目、需求（Epic/Story）与缺陷（Defect）同步为 Markdown | 2026-12-08 |
| internal/types/datasource.go、internal/datasource/connector.go、internal/container/container.go | 注册 `jira` 连接器类型、元数据与容器初始化 | 2026-12-08 |
| internal/types/knowledge.go | 新增 `ChannelJira = "jira"` 来源渠道 | 2026-12-08 |
| frontend/src/views/settings/HoneywellSettings.vue、Settings.vue、config/settingsAccess.ts | 设置页新增「企业集成 → Honeywell 集成」：站点地址 + PAT、Confluence/Jira 连接测试、抓取入口、同步源列表 | 2026-12-08 |
| frontend/src/views/knowledge/settings/DataSourceEditorDialog.vue | 数据源向导支持 Jira：凭据字段、内容类型（需求/缺陷/全部）、附加 JQL、评论开关、项目选择，并支持从设置页带预设打开 | 2026-12-08 |
| frontend/src/views/knowledge/{KnowledgeBase.vue,components/DocumentListView.vue} | 知识库来源筛选与文档来源标签支持 Jira | 2026-12-08 |
| frontend/src/i18n/locales/** | 新增 `honeywell`、`datasource.jira.*`、`datasource.connector.jira`、`settings.navGroups.enterprise`、`knowledgeBase.channelJira` 六语言文案 | 2026-12-08 |

## 我故意删除或关闭的能力
| 路径 / 功能 | 原因 |
|-------------|------|
| | |

## 合并官方记录
| 日期 | 官方版本 | 有没有冲突 | 备注 |
|------|----------|------------|------|
| | | | |