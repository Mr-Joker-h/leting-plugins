# 乐听插件仓库规则

## 新增插件必须同步设计图标

- 每次新增插件时，必须参考私有插件仓库 `F:\leting-plugins-private`（`Mr-Joker-h/leting-plugins-private`）的图标风格设计专属图标，参考样例：`plugins/scraper/web/icon.svg`、`plugins/ai/web/icon.svg`。
- 图标源文件固定为 `plugins/<slug>/web/icon.svg`：128×128 SVG，深色渐变圆角方形底板（`x=4 y=4 width=120 height=120 rx=28`）、顶部径向高光、1.5px 半透明描边；中心为体现插件能力的简洁几何符号，不用文字；主色沿用 `#F4EDE4` / `#F0B76F` / `#E8A75D` / `#FFE2AE`，可加低饱和辅色与星芒光点。
- 新增或更新图标后运行 `python scripts/embed_icon.py --slug <slug>`，将内联 base64 data URI 写入根目录 `leting-market.json` 对应条目的 `icon` 字段；图标规范详见 `docs/PLUGIN_DEVELOPMENT.md` 第 3.1.1 节。
- 提交前运行 `python scripts/validate.py --market leting-market.json --plugins-dir plugins --repo Mr-Joker-h/leting-plugins` 确认索引与图标合法。

## 插件设计原则

- 插件配置只保留该插件运行必需的内容（凭据、目标地址、插件自身开关等）；完成插件后，跨插件通用的设置（例如通知的消息接收人、通知类型过滤、站点地址、启用哪些渠道）放在宿主程序设置中统一配置，插件只读取宿主下发的配置或事件参数。
- 通知插件按单渠道实现：一个插件只实现一个推送渠道并声明 `capabilities: ["notify"]` 与 `provides: ["notify.channel.<渠道标识>"]`（如 Telegram 插件为 `notify.channel.telegram`）；不在插件内嵌多渠道选择或为其他渠道预留字段。其他推送渠道由独立插件实现，由宿主通知中心从已安装的通知插件中列出渠道供管理员勾选。
