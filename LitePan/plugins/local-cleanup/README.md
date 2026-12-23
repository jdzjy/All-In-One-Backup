# 垃圾清理插件

垃圾清理插件把原有的「垃圾清理工具」界面迁入 `.lpp`：界面来自插件包内的 `ui/index.html`。
扫描、删除和复核仍由宿主 `spacecleanup` 服务执行，插件只通过 Open API 的
`cleanup.scan` / `cleanup.execute` 权限访问。

- 权限：`cleanup.scan`（扫描、读取最近报告）、`cleanup.execute`（执行扫描结果中的清理项）
- 入口：增强工具页的「垃圾清理」插件卡，按钮「开始扫描」
- 界面：`ui/index.html`，由宿主在 iframe 中打开，通过消息桥调用 Open API
- 日志和删除结果由宿主服务返回，插件不直接操作本地文件或数据库；只有「视频海报草稿」项使用当前浏览器的 IndexedDB（与视频海报插件共用同一份草稿），勾选后由清理界面直接清除
- 可清理项由宿主 `cleanup/scan` 返回，界面另含浏览器「视频海报草稿」项（本次待处理视频和候选帧，删除后会丢失进度，默认不勾选）；共享工具目录 `data/tools`（例如 FFmpeg）属于用户持久化数据，不进入清理

## 构建

在仓库根执行：

```bash
bash scripts/build-local-cleanup-lpp.sh
```

脚本会先构建 `web/src` 之外的插件 UI，再生成
`dist/local-cleanup-1.0.lpp`，其中包含四个平台的可执行文件、manifest、
logo、README 和 `ui/` 静态资源。
