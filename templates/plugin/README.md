# 乐听插件模板（leting-plugin-template）

最小可运行的乐听（LeTing）插件模板，演示完整契约：

- `manifest.json`：清单、权限、配置 schema、UI 槽位与静态页面；
- `cmd/leting-plugin-template/main.go`：回环监听、stdout ready 握手、Bearer 鉴权、`/v1/*` 协议端点、`/plugin/*` 代理业务路由、stdin EOF 自退与优雅关闭；
- `web/panel/`：iframe 页面（相对路径资源、无内联脚本、通过宿主代理调用后端）；
- `manifest_test.go`：使用公共 SDK 校验 manifest 契约。

## 使用步骤

1. 复制本目录到目标仓库的 `plugins/<slug>/`（或独立插件仓库根目录）。
2. 全局替换：
   - 模块名 `github.com/example/leting-plugin-template` → 你的模块路径；
   - 插件 ID `com.example.template` → 你的插件 ID（正则 `^[a-z0-9][a-z0-9._-]{2,63}$`）；
   - 二进制名 `leting-plugin-template` → 你的二进制名（同时重命名 `cmd/` 子目录）；
   - `manifest.json` 的 `name`、`version`、`author`、`homepage`、`description`、`capabilities`、`permissions`。
3. 发布前删除本目录 `go.mod` 中的本地 `replace`（或保留指向本地 SDK 路径），并改为固定 SDK 版本：
   ```bash
   go get github.com/Mr-Joker-h/leting-plugins/sdk/go@v0.1.0
   ```
4. 若放入单仓多插件仓库，先在根目录 `leting-market.json` 登记元数据条目（`versions: []`），再按 `<slug>-v<version>` 打 tag 发布。
5. 新增插件必须参考私有插件仓库 `leting-plugins-private` 的图标风格设计 `web/icon.svg`（128×128 深色渐变圆角方形 + 中心语义符号 + 暖棕橙配色 + 星芒光点；规范见 `docs/PLUGIN_DEVELOPMENT.md` 第 3.1.1 节），并在市场索引的 `icon` 字段写入对应的内联 base64 data URI（可用 `python scripts/embed_icon.py --slug <slug>` 回填）。

## 校验与本地运行

```bash
go test ./...
go vet ./...

# 在公开插件仓库根目录执行契约校验
python scripts/validate.py --manifest templates/plugin/manifest.json
```

手动启动：

```powershell
$env:LETING_DATA_DIR = "$env:TEMP\leting-plugin-template-data"
$env:LETING_PLUGIN_TOKEN = "dev-token"
go run ./cmd/leting-plugin-template --listen 127.0.0.1:0
```

stdout 会输出单行 ready JSON（含随机端口），随后可用 `Authorization: Bearer dev-token` 调用 `/v1/health`。

## 必须遵守的契约

- 只绑定回环地址，`--listen` 拒绝空 host 与外网地址；
- stdout 只输出 ready 行，日志一律写 stderr；不打印 Token/密钥；
- 所有 `/v1/*` 与 `/plugin/*` 路由校验 `LETING_PLUGIN_TOKEN`（常量时间比较）；
- 用户触发的宿主 Bridge 调用必须携带 `X-Leting-Acting-User-Id`（来自入站 `X-Leting-User-Id`），系统/后台调用不带；
- `secret` 配置不回显明文，错误响应脱敏；
- 完整规范见 `docs/PLUGIN_DEVELOPMENT.md` 与 `contract/v1/`。
