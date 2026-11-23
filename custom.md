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

## 我故意删除或关闭的能力
| 路径 / 功能 | 原因 |
|-------------|------|
| | |

## 合并官方记录
| 日期 | 官方版本 | 有没有冲突 | 备注 |
|------|----------|------------|------|
| | | | |