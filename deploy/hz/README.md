# 在已有 PostgreSQL 和 Redis 上部署 hz-sub2api

在生产宿主机上准备一份包含本目录的完整 `main` 源码。脚本用仓库根目录的 Dockerfile 构建 `hz-sub2api:main`，发布端口 `18080:8080`。运行环境需要 Python 3.7+、Docker 和支持 `up --wait-timeout` 的 Docker Compose v2。

## 首次部署

从这份源码的根目录执行以下命令。

```sh
cd deploy/hz
python3 deploy.py init
vi .env
python3 deploy.py up
curl -fsS http://127.0.0.1:18080/health
```

`init` 以权限 `0600` 创建 `.env`，并生成此实例专用的管理员初始密码、JWT 密钥和 TOTP 加密密钥。填写已有 PostgreSQL、Redis 的密码，修改管理员邮箱，妥善保存此文件。每行直接写 `名称=值`，保留密码中的字面字符，外层无需引号。

| `.env` 字段 | 默认配置及用途 |
| --- | --- |
| `POSTGRES_CONTAINER` | 现有容器 `sub2api-ray-infra-ray-postgres-1`，也是应用在共享网络内访问 PostgreSQL 的主机名 |
| `POSTGRES_NETWORK` | 默认留空。脚本读取 PostgreSQL 容器当前加入的自定义网络。如果有多个，按脚本列出的名称选填一个 |
| `POSTGRES_USER`、`POSTGRES_PASSWORD` | 默认角色 `sub2api`，密码填现有角色的原始密码。首次建库需要该角色能连接维护库 `postgres` 并具有 `CREATEDB` 权限 |
| `POSTGRES_DB`、`DATABASE_PORT` | `hz-sub2api`、`5432`。应用通过 Docker 网络连接数据库 |
| `DATABASE_MAX_OPEN_CONNS`、`DATABASE_MAX_IDLE_CONNS` | 此应用进程最多打开 256 个连接，其中最多保留 128 个空闲连接。空闲上限须小于等于打开上限 |
| `DATABASE_CONN_MAX_LIFETIME_MINUTES`、`DATABASE_CONN_MAX_IDLE_TIME_MINUTES` | 默认最长存活 30 分钟、最长空闲 5 分钟。当前程序接受 1～1440 分钟，填 0 或超过 1440 会回退到各自默认值 |
| `REDIS_CONN_STRING` | `redis://:<my-redis-password>@host.docker.internal:6379/2`。密码中的特殊字符按 URL 编码，例如 `@` 写作 `%40`、`%` 写作 `%25`。脚本解码密码并向应用传入 `REDIS_DB=2` |
| `HOST_PORT` | 默认 `18080`，容器内固定监听 `8080` |
| `ADMIN_EMAIL`、`ADMIN_PASSWORD` | 首次初始化时创建的管理员登录凭据。后续改管理员密码请在应用内操作 |

`up` 先构建镜像，再按需创建以 `sub2api` 为所有者的数据库 `"hz-sub2api"`。应用首次启动会建表并创建管理员。脚本等待容器健康检查通过后返回。浏览器访问 `http://服务器地址:18080`，使用 `.env` 中的管理员凭据登录。

## 更新及检查

已有 `.env` 可从 `.env.example` 复制上述四个 `DATABASE_*` 连接池字段。重新执行 `python3 deploy.py up` 后，用以下命令查看应用启动时记录的实际连接池配置。

```sh
docker logs hz-sub2api 2>&1 | grep -F 'database connection pool configured' | tail -1
```

共享 PostgreSQL 的 `max_connections`、`shared_buffers`、`effective_cache_size` 和 `maintenance_work_mem` 由数据库服务自身配置。要使用对应的 `POSTGRES_*` 变量，需在管理 PostgreSQL 容器的 Compose 中将它们映射到 `postgres -c` 启动参数。只在 `deploy/hz/.env` 填写不会改变共享数据库。可在宿主机查询服务端实际值：

```sh
docker exec sub2api-ray-infra-ray-postgres-1 psql -X -U sub2api -d postgres \
  -c 'SHOW max_connections' -c 'SHOW shared_buffers' \
  -c 'SHOW effective_cache_size' -c 'SHOW maintenance_work_mem'
```

更新这份源码或修改配置后，在同一目录重新执行 `python3 deploy.py up`。已有数据库会复用，应用配置保存在独立卷 `hz-sub2api_data`。

```sh
docker inspect --format '{{.State.Health.Status}}' hz-sub2api
docker port hz-sub2api 8080/tcp
curl -fsS http://127.0.0.1:18080/health
```
