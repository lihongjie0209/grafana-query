---
name: grafana-query
description: 使用 gq 命令行通过 Grafana 查询 Prometheus、Loki、MySQL、PostgreSQL 和 Elasticsearch，并管理 Grafana 环境及数据源连接配置。适用于通过 Grafana 查指标、日志、SQL 或增删改查数据源的任务。
---

# Grafana Query（gq）

使用本机 `gq`，所有数据查询经过 Grafana；数据源 CRUD 指连接配置管理。目标 Grafana 10–12，不直连底层数据库。

## 连接与发现

先运行 `gq --help`、`gq config list` 查看当前能力与环境。命令不存在时，在项目目录执行 `make install`，确认安装目录在 PATH 中；不要假定所有机器都安装在相同位置。

使用 `gq --profile NAME ds list` 获取数据源 UID、名称、类型，不猜测 UID。必要时用 `ds get UID` 检查配置、`ds health UID` 检查连通性。

```sh
gq config set dev --url https://grafana.example.com --token-env GRAFANA_DEV_TOKEN
gq config use dev
gq --profile dev ds list
```

Token 由用户在环境中提供，优先使用 `--token-env` 保存环境变量名称；不要将真实 Token 写进示例、查询文件或回答。已有环境可直接用 `--profile`，不必改变默认环境。连接支持 `GQ_URL`、`GQ_TOKEN`、`GQ_PROFILE`、`GQ_ORG_ID`、`GQ_TIMEOUT`、`GQ_CONFIG`，显式参数优先。配置由 CLI 管理，文件虽名为 `config.yaml`，当前只读取 JSON 编码。

## 查询

默认 JSON 保留 Grafana 返回结构；`-o table` 适合终端阅读。用数据源真实类型选择表达式：

```sh
gq --profile dev query -d PROM_UID --expr 'up' --instant
gq --profile dev query -d LOKI_UID --expr '{app="api"} |= "error"' --limit 100
gq --profile dev query -d MYSQL_UID --expr 'SELECT * FROM orders LIMIT 10'
gq --profile dev query -d PG_UID --expr 'SELECT now()'
gq --profile dev query -d ES_UID --expr 'level:ERROR'
```

- 默认时间范围为 `now-1h` 至 `now`；通过 `--from`、`--to` 指定 Grafana 相对时间或毫秒时间戳。
- `--interval 10s`、`--max-data-points 1000` 控制快捷查询参数。`--instant` 仅用于 Prometheus/Loki，`--limit` 用于日志。
- ES 快捷入口为 Lucene 日志查询，不把 Elasticsearch 原生 DSL 当作 `--expr`。
- SQL 使用数据库对应语法，支持交给 Grafana 处理的 SQL 宏；不展开 Dashboard 变量，也不执行前端转换。普通查数使用有界 SELECT，不把查询需求扩展为数据写入。

复杂 ES 聚合、多查询和其他后端插件使用 `gq query -f request.json`，或 `-f -` 从标准输入读取。输入为完整 `/api/ds/query` 请求体，不能与快捷查询参数混用：

```json
{"from":"now-1h","to":"now","queries":[{"refId":"A","datasource":{"uid":"PROM_UID","type":"prometheus"},"expr":"up","range":true,"intervalMs":1000,"maxDataPoints":1000}]}
```

构造复杂模型前先检查对应 Grafana 版本的插件模型，或采用用户提供的 Query Inspector 请求；不同插件没有通用查询语言。

## 数据源连接配置管理

```sh
gq ds get UID
gq ds create -f datasource.json
gq ds update UID -f changes.json
gq ds delete UID
gq ds health UID
```

创建示例：

```json
{"name":"metrics","type":"prometheus","url":"http://prometheus:9090","access":"proxy","jsonData":{}}
```

更新前读取现有配置，提交实现用户意图的最小变更；对象递归合并，数组整体替换。未提交字段保持现值。新密钥通过 `secureJsonData` 传入；`secureJsonFields` 是密钥存在状态，不能用作真实密钥。

`delete` 不交互确认，明确目标 UID 后只执行用户授权的删除。查询授权不意味着可以修改连接配置。

## 结果与故障

结果写 stdout，错误写 stderr；失败退出非零，Ctrl+C 为 130。检查 `results` 中各 refId 的错误，不能只看 HTTP 状态；部分查询失败时可能仍有可用结果。说明哪些查询成功、哪些失败，不把失败当作无数据。

排查时区分连接/认证、Grafana 数据源权限、插件模型不兼容、查询语法及超时。需要密钥时只请求用户在环境中配置；不要输出认证头或凭据。尚未实连验证的插件行为应如实说明。

## Manager Cookie 认证（v0.1.1+）

先用 `gq --version` 和 `gq --help` 确认安装版包含 `--cookie-name`、`--cookie-env`。从 v0.1.1 起正式支持。使用外部 Manager Cookie 时不能把 Cookie 值传给 `--token`；通过 passman 环境注入，再指定 Cookie 名与环境变量名，值不保存到 profile。例如：

```sh
passman run --env GQ_MANAGER_TOKEN=manager/example#managertoken -- gq --url https://manager.example.com/grafana --cookie-name managertoken --cookie-env GQ_MANAGER_TOKEN ds list
```

HTTP 500 不足以判断路径或插件兼容问题，应比较同一路径在正确认证下的结果。Grafana 9.x 需按实测说明兼容范围。不要为排障修改生产数据源；只在任务授权范围内维护本地 CLI。

## Grafana 账号密码（HTTP Basic Auth）

v0.1.1+ 支持 `--username`、`--password-env`、`--password`，对应环境变量 `GQ_USERNAME`、`GQ_PASSWORD_ENV`、`GQ_PASSWORD`。先确认服务端启用 Basic Auth；此方式不是网页登录，不替代 Doris Manager Cookie。远程连接使用 HTTPS。

优先将密码通过 passman 注入 `GQ_PASSWORD`，或通过 `--password-env` 指向已注入的变量；不要在命令参数中使用真实密码。profile 仅保存用户名和环境变量名称：

```sh
gq config set basic --url https://grafana.example.com --username reader --password-env GRAFANA_PASSWORD
gq --profile basic ds list
```

密码取值：`--password` / `GQ_PASSWORD` 优先于 `--password-env` 指向的变量，再使用 profile 的 `password_env`。Basic Auth 与有效 Bearer Token 冲突会在发请求前报错，切换正确 profile 并检查 `GQ_TOKEN`，不要静默丢弃某一认证方式。密码不会写入 profile。重定向不自动跟随。401/403 应报告认证或权限错误，不自动猜密码、重试登录或改服务端认证配置。
