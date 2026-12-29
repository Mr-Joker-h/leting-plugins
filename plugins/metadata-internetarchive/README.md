# Internet Archive 元数据插件（com.leting.metadata.internetarchive）

乐听首方公开元数据插件：仅调用 **Internet Archive 官方 Advanced Search API**，提供图书/小说（含公版图书与公版音频条目）元数据候选，不抓取网页。

- 插件 ID：`com.leting.metadata.internetarchive`
- 二进制名：`leting-plugin-metadata-internetarchive`
- 版本：`1.0.0`（插件协议 `apiVersion: 1`，最低宿主 `0.1.1`）
- 支持类型：`book`、`novel`
- 官方接口：
  - `GET https://archive.org/advancedsearch.php`
  - 封面：`https://archive.org/services/img/{identifier}`
  - 条目页：`https://archive.org/details/{identifier}`
- 使用说明：<https://archive.org/developers/>

## 配置

| 字段 | 类型 | 说明 |
|---|---|---|
| `contactEmail` | string，可选 | 元数据检索无需 API Key；此字段仅附加到 `User-Agent` 联系信息 |
| `proxy` | string，可选 | 出站代理：`http://`、`https://`、`socks5://`、`socks5h://` |
| `timeoutSeconds` | integer | 单次请求超时，1–120 秒，默认 10 |

## 行为

- 查询：`title:("书名")[ AND creator:("作者")] AND mediatype:(texts OR audio)`，`rows=10`、`output=json`、按下载量排序；
- 请求字段：`identifier,title,creator,description,subject,language,mediatype,collection,date`；
- 兼容字符串/数组型元数据字段，描述去除 HTML 标签并解码实体；
- 400 提示查询无效，429/503 提示稍后重试；
- 结果最多 10 条，统一由共享运行时去空、去重、截断并规范 URL。

## 开发

```bash
cd F:\leting-plugins
go test ./plugins/metadata-internetarchive/... ./internal/officialplugin/...
go vet ./...
```
