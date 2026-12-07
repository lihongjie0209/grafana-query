# Grafana Query (gq)

通过 Grafana HTTP API 查询数据源及管理连接配置。目标 Grafana 10–12。

```sh
go build -o gq ./cmd/gq
export GRAFANA_DEV_TOKEN=your-token
./gq config set dev --url https://grafana.example.com --token-env GRAFANA_DEV_TOKEN
./gq config use dev
./gq ds list
./gq ds get UID
./gq ds create -f datasource.json
./gq ds update UID -f changes.json
./gq ds health UID
./gq ds delete UID
./gq query -d PROM_UID --expr 'up'
./gq query -d LOKI_UID --expr '{app="api"} |= "error"'
./gq query -d MYSQL_UID --expr 'SELECT * FROM orders LIMIT 10'
./gq query -d PG_UID --expr 'SELECT now()'
./gq query -d ES_UID --expr 'level:ERROR'
./gq query -f request.json
./gq completion zsh
```

默认输出完整 JSON，`-o table` 查看表格。查询默认最近一小时，可用 `--from`、`--to` 指定 Grafana 相对时间或毫秒时间戳；`--instant` 支持 Prometheus/Loki。复杂 ES 聚合和其他插件通过 `-f` 传入完整 Grafana `/api/ds/query` 请求。

连接参数 `--profile --url --token --org-id --timeout --config` 支持同名 `GQ_*` 环境变量（横线改下划线）。显式参数优先于环境变量和配置。配置文件使用 JSON 编码（兼容 YAML），默认在用户配置目录 `gq/config.yaml`。使用 `config list/show/delete` 管理环境，显示时隐藏 Token。建议保存 Token 的环境变量名称。

数据源创建文件示例：
```json
{"name":"metrics","type":"prometheus","url":"http://prometheus:9090","access":"proxy","jsonData":{}}
```
修改文件递归合并对象、替换数组。未提交的字段和密钥保持原值。删除直接执行。`-f -` 从标准输入读取。

完整查询示例：
```json
{"from":"now-1h","to":"now","queries":[{"refId":"A","datasource":{"uid":"PROM_UID","type":"prometheus"},"expr":"up","range":true,"intervalMs":1000,"maxDataPoints":1000}]}
```

不展开 Dashboard 变量，不执行前端转换，不直连数据库。实际查询及 SQL 权限由 Grafana 和底层数据源控制。

## 本地一键安装

需要 Go 1.25+、GNU Make 和 `install`（Linux/macOS/WSL）。

```sh
make install
export PATH="$HOME/.local/bin:$PATH"
gq --help
```

默认将二进制安装到 `~/.local/bin/gq`，Skill 安装到 `${CODEX_HOME:-$HOME/.codex}/skills/grafana-query/SKILL.md`。重新打开 Agent 会话后可发现 Skill，也可使用 `$grafana-query` 调用。Skill 源文件位于 `skills/grafana-query/SKILL.md`。

```sh
make install BINDIR="$HOME/bin" SKILLDIR="$HOME/.agents/skills"
make install-bin      # 仅安装二进制
make install-skill    # 仅安装 Skill
make test            # 测试与静态检查
```

重复安装更新同名二进制及 Skill 文档，不修改 Grafana 连接配置。WSL 中默认安装到 Linux 用户目录；以上命令不会安装 Windows 原生二进制。

## 发布包与 CI

从 [GitHub Releases](https://github.com/lihongjie0209/grafana-query/releases) 下载对应系统与架构的压缩包（Linux/macOS 为 tar.gz，Windows 为 zip）。每个包包含 `gq`、README 和 `skills/grafana-query/SKILL.md`，另提供独立 Skill 包和 `SHA256SUMS`。

Linux/macOS 解压后可安装：

```sh
install -Dm755 gq "$HOME/.local/bin/gq" # macOS 可先 mkdir -p，再 install -m755
mkdir -p "${CODEX_HOME:-$HOME/.codex}/skills/grafana-query"
cp skills/grafana-query/SKILL.md "${CODEX_HOME:-$HOME/.codex}/skills/grafana-query/"
```

主分支和 PR 自动执行 race 测试、vet、依赖一致性、lint、漏洞检查和六个平台打包。推送 `vX.Y.Z` 标签会检查并发布 GitHub Release。维护者也可在本地验证打包：

```sh
python3 scripts/package.py --version 0.1.1
```

## Cookie 认证

从 v0.1.1 起支持 Cookie 认证。对于经外部 Manager 登录的内嵌 Grafana，可使用 `--cookie-name NAME --cookie-env ENV_NAME`；后者是环境变量名称，值不会写入 profile。两参数必须同时提供；重定向仍然不自动跟随。

通过 passman 注入 Cookie 值，再运行 `gq`，不要把 Cookie 字面值放入参数、配置或日志。Bearer Token 与 Manager Cookie 属于不同认证机制，不能将 Manager Cookie 值当成 `--token` 使用。Grafana 9.x 的兼容性应以实际接口验证为准。

v0.1.1 同时修复无载荷 GET/DELETE 携带 JSON `null` 请求体，兼容部分 Manager 反向代理。已在 Doris Manager 内嵌 Grafana 9.5.16 验证数据源列表与 Prometheus `vector(1)` 即时查询；这不代表所有 9.x 插件均已验证。

## Grafana 账号密码认证

从 v0.1.1 起支持 HTTP Basic Auth。Grafana 服务端需启用 Basic Auth；它不执行网页登录，也不将账号密码换成 Manager Cookie。远程连接建议使用 HTTPS。

直接通过环境变量使用（避免密码进入命令历史）：

```sh
export GQ_USERNAME=reader
# GQ_PASSWORD 通过受保护的环境或 passman 注入
gq --url https://grafana.example.com ds list
```

或保存用户名及密码环境变量名称（不保存密码）：

```sh
gq config set dev-basic --url https://grafana.example.com \
  --username reader --password-env GRAFANA_PASSWORD
gq --profile dev-basic ds list
gq --profile dev-basic query -d PROM_UID --expr up --instant
```

参数 `--username`、`--password-env`、`--password` 分别支持 `GQ_USERNAME`、`GQ_PASSWORD_ENV`、`GQ_PASSWORD`。密码解析顺序为显式 `--password` / `GQ_PASSWORD` → 指定密码环境变量；`--password-env` / `GQ_PASSWORD_ENV` 覆盖 profile 中的变量名称。`--password` 可用，但不建议在交互命令中放置真实密码。

如果凭据由 passman 管理，使用已存在的引用注入：

```sh
passman run --env GQ_PASSWORD=<entry>#<password-field> -- \
  gq --url https://grafana.example.com --username reader ds list
```

Basic Auth 与 Bearer Token 不可同时使用（包括环境和 profile 中的 Token）；选择对应 profile 并清除冲突的 `GQ_TOKEN`。Cookie 可与 Basic Auth 组合用于有额外网关认证的环境。账号密码缺失或用户名包含冒号时在发送请求前报错。认证头不会通过重定向发送至其他地址。


## v0.1.1 更新

- 新增 Grafana HTTP Basic Auth，支持用户名、密码环境变量和只保存环境变量名称的 profile。
- 新增 Cookie 环境注入认证，支持内嵌 Grafana 的外部 Manager 登录态。
- 修复无载荷 GET/DELETE 请求携带 JSON `null` 导致的代理兼容问题。
- 增加认证冲突、缺失凭据、子路径及重定向回归测试；同步更新 Skill。

发布前完成自动化接口测试；Manager 内嵌 Grafana 9.5.16 的数据源列表与 Prometheus 即时查询已实测，Basic Auth 使用模拟 HTTP 服务验证，尚未对真实 Grafana 账号验证。
