# 乐听插件仓库规则

## 新增插件必须同步设计图标

- 每次新增插件时，必须参考私有插件仓库 `F:\leting-plugins-private`（`Mr-Joker-h/leting-plugins-private`）的图标风格设计专属图标，参考样例：`plugins/scraper/web/icon.svg`、`plugins/ai/web/icon.svg`。
- 图标源文件固定为 `plugins/<slug>/web/icon.svg`：128×128 SVG，深色渐变圆角方形底板（`x=4 y=4 width=120 height=120 rx=28`）、顶部径向高光、1.5px 半透明描边；中心为体现插件能力的简洁几何符号，不用文字；主色沿用 `#F4EDE4` / `#F0B76F` / `#E8A75D` / `#FFE2AE`，可加低饱和辅色与星芒光点。
- 新增或更新图标后运行 `python scripts/embed_icon.py --slug <slug>`，将内联 base64 data URI 写入根目录 `leting-market.json` 对应条目的 `icon` 字段；图标规范详见 `docs/PLUGIN_DEVELOPMENT.md` 第 3.1.1 节。
- 提交前运行 `python scripts/validate.py --market leting-market.json --plugins-dir plugins --repo Mr-Joker-h/leting-plugins` 确认索引与图标合法。
