# Bangumi 元数据插件（com.leting.metadata.bangumi）

乐听首方公开元数据插件：仅调用 **Bangumi 官方 API v0**，提供图书/小说/轻小说元数据候选，不抓取网页。

- 插件 ID：`com.leting.metadata.bangumi`
- 二进制名：`leting-plugin-metadata-bangumi`
- 版本：`1.0.0`（插件协议 `apiVersion: 1`，最低宿主 `0.1.1`）
- 支持类型：`book`、`novel`
- 官方接口：
  - `POST https://api.bgm.tv/v0/search/subjects?limit=10&offset=0`（`filter.type=[1]`）
  - `GET https://api.bgm.tv/v0/subjects/{id}`（最多补全 4 条）
- API 文档：<https://bangumi.github.io/api/>

## 配置

| 字段 | 类型 | 说明 |
|---|---|---|
| `bangumiAccessToken` | secret，可选 | Bangumi 个人访问令牌；填写后以 `Authorization: Bearer` 发送 |
| `proxy` | string，可选 | 出站代理：`http://`、`https://`、`socks5://`、`socks5h://` |
| `timeoutSeconds` | integer | 单次请求超时，1–120 秒，默认 10 |

## 行为

- 使用可识别的 `User-Agent`（`LeTing/<版本>`）；
- 候选映射：`name_cn`/`name`、`summary`、`infobox`（作者/类型/风格）、`tags`（按计数排序取前 20）、`images`、`id`；
- 搜索缺少字段时顺序补全最多 4 条 subject 详情，降低请求并发；
- 401/403 提示检查 `bangumiAccessToken`，429 提示稍后重试；
- 结果最多 10 条，统一由共享运行时去空、去重、截断并规范 URL。

## 开发

```bash
cd F:\leting-plugins
go test ./plugins/metadata-bangumi/... ./internal/officialplugin/...
go vet ./...
```
