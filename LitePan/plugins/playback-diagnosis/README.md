# 播放诊断插件

这是 LitePan 的第一方只读插件，演示 `.lpp` 安装、权限授予和 JSON Lines 子进程协议。

## 协议

宿主通过 stdin 发送一行：

```json
{"type":"invoke","request_id":"...","tool":"playback-diagnosis","input":{"account_id":1,"file_id":"...","user_agent":"..."}}
```

插件通过 stdout 返回一行：

```json
{"type":"result","request_id":"...","result":{"ok":true,"title":"播放诊断","summary":"探测通过 · 302 直链","items":[]}}
```

stderr 写日志。宿主注入 `LITEPAN_API_BASE_URL` 和 `LITEPAN_PLUGIN_TOKEN`，插件只通过
`/api/open/v1` 访问宿主数据。权限仅为 `accounts.read`、`files.read` 和 `playback.probe`。manifest 的 `author` 为 `ponphil`。
文件输入声明 `file_filter: "media"`，宿主使用公共 FolderPickerModal 的文件模式：左侧账号栏、右侧目录与媒体文件列表，点击文件即可选择并回填账号和文件；非媒体文件隐藏，媒体扩展名取系统 STRM 默认扩展名。

## 构建 `.lpp`

在仓库根执行：

```bash
bash scripts/build-playback-diagnosis-lpp.sh
```

产物为 `dist/playback-diagnosis-1.0.lpp`，同时包含 darwin-arm64、linux-amd64、
linux-arm64 和 windows-amd64 的可执行文件。

## 结果徽章样式

manifest 的 `style: "style.css"` 指向包内可选样式文件。宿主只把 CSS 通过 `@scope` 注入结果摘要徽章，不开放按钮、输入框或选择器。稳定钩子：`[data-plugin-result-badge]`（`:scope`）、`data-plugin-result-state="success"|"failure"`、`[data-plugin-result-badge-main]`、`[data-plugin-result-badge-sub]`。

`logo.png` 是可选图标（PNG，≤256 KiB）；有则插件卡片和安装弹窗使用它，否则使用名称首字的渐变图标。
