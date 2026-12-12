# ray 分支：Linux 双实例 Docker Compose 部署

**现有生产服务器连接、只读数据库/Redis 查询、实际部署位置与路由：参见 [AI 远程运维手册](../docs/ai-remote-ops.md)。**

**旧服务器迁移到新服务器：请使用 [数据库迁移指南](db-transfer.md)，按 pg_dump/pg_restore 完成恢复后再执行 deploy.sh。**

**已有生产数据库、希望只运行一个 `.sh` 管理 master/slave：请使用 [ops.sh 一键运维说明](OPS.md)。该入口接续原库，允许旧应用已停止，不创建 PostgreSQL/Redis，也不初始化空库。**

下文 `deploy.sh` 用于全新部署；已有生产环境不要执行它的 `init / infra-up / up all` 流程。

本目录从当前源码构建包含 `ray` 专有功能的镜像，部署两个可以独立启停、更新的应用实例，并共享一套 PostgreSQL 和 Redis。

## 部署结构

| Compose 项目 | 服务 | 宿主机端口 | 数据 |
| --- | --- | --- | --- |
| `sub2api-ray-master` | `master` | `8080` | 独立 `master_data` 卷；日志在 `data/master/logs/` |
| `sub2api-ray-slave` | `slave` | `8081` | 独立 `slave_data` 卷；日志在 `data/slave/logs/` |
| `sub2api-ray-infra` | `ray-postgres` | 不向宿主机发布 | 共享数据库卷 |
| `sub2api-ray-infra` | `ray-redis` | `6379` | 共享 Redis 卷 |

服务名和脚本参数统一使用 `master`、`slave`。两个应用容器内部都监听 8080，通过宿主机端口区分。

三个项目通过 `sub2api-ray-shared` 网络连接。应用项目引用外部网络，不拥有基础服务；单独 `up/stop/restart` 某个应用不会创建、停止或重建另一个应用或数据库/Redis。

`master/slave` 是部署名称，两者运行完整程序。它们不是数据库复制主从，不会因此自动分配程序内部后台任务，也没有自动流量切换。后台任务沿用项目已有的分布式锁/选主实现。

**独立的是进程和部署生命周期，业务数据并不隔离。** 用户、账号、API Key、设置、用量来自同一个数据库；Redis DB、会话和并发状态也共享。任一实例修改公共设置会影响另一实例，数据库/Redis 故障会影响两者。

## 环境要求

- Linux，Bash 4+、Git、OpenSSL。
- Docker Engine（启用 BuildKit）、Docker Buildx 及 Docker Compose 插件 **v2.20+**。
- 当前用户可以执行 `docker`；8080 和 8081 未被其他服务占用。
- 完整 `ray` 分支源码。首次构建包含前端和 Go 后端，建议准备至少 8 GB 可用内存及足够磁盘空间。

检查安装：

```bash
docker version
docker buildx version
docker compose version
openssl version
```

## 首次部署

如果 GitHub 上还没有 `ray` 分支，先在维护源码的机器执行 `git push -u origin ray`。部署脚本不会执行 Git 推送。

在 Linux 服务器执行：

```bash
git clone --branch ray https://github.com/ljdzxx/sub2api.git
cd sub2api/deploy-ray

# 生成一次公共配置和随机密码，不会覆盖已有 .env
bash deploy.sh init

# 至少修改 ADMIN_EMAIL；管理员初始密码在 ADMIN_PASSWORD 中
nano .env

bash deploy.sh check
bash deploy.sh build all
bash deploy.sh up all
bash deploy.sh status

curl -fsS http://127.0.0.1:8080/health
curl -fsS http://127.0.0.1:8081/health
```

访问：

- master：`http://服务器IP:8080`
- slave：`http://服务器IP:8081`

两边使用同一个管理员账号。`ADMIN_EMAIL/ADMIN_PASSWORD` 用于空数据库初始化；修改环境变量不会重置已有管理员密码。

`ADMIN_PASSWORD` 可以省略或留空，已有用户的数据库会跳过管理员初始化。空数据库未设置该密码时，程序会生成随机密码并在首次初始化日志中输出，请保存该密码。`init` 仍会为全新部署生成密码并写入 `.env`。

## 接入已有生产容器，只增加 8081

如果当前已经有 `sub2api`（8080）、`sub2api-postgres`、`sub2api-redis`，使用以下流程。
此时不用前面的 `init / infra-up / up all`，也不用普通 `deploy.sh` 管理这个接入实例。

在 Linux 服务器的完整 `ray` 源码目录中：

```bash
cd deploy-ray
python3 prepare-existing.py

# 后续命令始终带这个项目名和配置文件
docker compose -p sub2api-ray-slave -f compose.existing.local.json config --quiet
docker compose -p sub2api-ray-slave -f compose.existing.local.json build slave

# 备份旧部署初始化的生产数据库；命令失败时不要继续启动
umask 077
mkdir -p backups
docker exec sub2api-postgres sh -c 'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' \
  > "backups/before-ray-$(date -u +%Y%m%dT%H%M%SZ).dump"

# 确认 ray 的数据库迁移与当前 8080 版本兼容后，才执行启动
docker compose -p sub2api-ray-slave -f compose.existing.local.json \
  up -d --no-deps --no-build --pull never --wait --wait-timeout 600 slave

curl -fsS http://127.0.0.1:8081/health
docker compose -p sub2api-ray-slave -f compose.existing.local.json logs --tail 100 slave
```

准备脚本只读三个运行中容器的元数据，自动选取它们已有的共同网络，复制当前应用的数据库/Redis/JWT/TOTP 等运行环境。
旧 Redis 没有密码也可复用，不会生成新密码；新实例数据库池默认 20/5，为原实例保留连接余量。
如果存在多个共同网络，使用 `python3 prepare-existing.py --network 实际网络名` 指定一个。
如果运行环境中没有固定 JWT/TOTP 密钥，脚本会停止，要求先核实原实例配置，不会擅自生成替代密钥。

生成的 `compose.existing.local.json` 含生产密钥，权限 600，已被 Git 和 Docker 构建上下文排除；不要上传或粘贴其完整内容。
它只定义 slave、独立应用数据卷和外部生产网络，不定义 master、PostgreSQL 或 Redis，也不会修改原部署目录。
重复执行准备脚本不会覆盖已有文件；需要重新读取生产设置时，先把旧文件移到安全备份位置。

单独停掉新增实例：

```bash
docker compose -p sub2api-ray-slave -f compose.existing.local.json stop slave
```

已有的 8080 容器不会被以上 Compose 命令重建或停止，但新版应用启动可能自动迁移共享数据库，公共设置/配额状态也会共享。
先确认新旧版本兼容；数据库迁移不兼容时，需要维护窗口或先使用独立数据库副本验证。

`up all` 先等待 PostgreSQL/Redis 健康，然后启动 master，待 master 初始化完成并健康后再启动 slave。首次空数据库安装不要从两个终端同时启动两个应用：数据库迁移有锁，但初始化管理员仍应按顺序完成。

也可以让 slave 首先启动，完全不启动 master：

```bash
bash deploy.sh build slave
bash deploy.sh infra-up
bash deploy.sh up slave
```

`init` 创建的 `.env` 权限为 600，包含数据库密码、Redis 密码、JWT 密钥、TOTP 密钥和管理员初始密码。两实例始终读取这一份文件；不要分别生成密钥。自定义密码含 `$` 时，在 `.env` 中用单引号包围该值。`.env` 不作为 Shell 脚本执行。

## 独立管理

`stop/restart/logs/status` 按 Docker Compose 的项目和服务标签定位已有容器，直接调用 Docker，不读取 `.env`，也不要求安装用的 `ADMIN_PASSWORD` 或可用的 Compose 配置。缺少 `.env`、管理员初始密码为空或配置仍有占位符时，也能停止应用和查看日志；`restart` 仍会先检查现有 PostgreSQL/Redis 是否健康。`up/check` 等部署命令继续校验运行配置。

`build` 只读取 `compose.build.yml`，不需要先执行 `init`，也不要求 `ADMIN_PASSWORD`、数据库/Redis 密码或 JWT/TOTP 密钥。已有 `.env` 时，仍由 Compose 读取其中的镜像标签和构建参数；没有 `.env` 时使用默认值及已导出的环境变量，不会创建 `.env`。`compose.app.yml` 继承同一份构建定义，避免构建与启动使用不同镜像。

Go 构建镜像默认跟随仓库版本，不建议在 `.env` 固定 `GOLANG_IMAGE`。`deploy.sh build` 会忽略旧模板写入的 `golang:1.27.3-alpine` 和 `golang:1.27.4-alpine` 默认行，不修改 `.env`。自定义镜像仍需满足 `backend/go.mod` 的版本要求；可用 `GOLANG_IMAGE=... ./deploy.sh build slave` 临时指定。直接使用 Docker Compose 构建时，请自行移除 `.env` 的旧默认行。

旧版 `build` 若报 `ADMIN_PASSWORD is missing a value`，原因是它读取了包含必填运行密钥的 `compose.app.yml`，Compose 在执行构建前就校验失败。请同时更新 `deploy.sh`、`compose.app.yml` 和新增的 `compose.build.yml`，再执行 `bash deploy.sh build master`；不必为了构建而生成或补填管理员密码。

旧版 `up master/slave` 若出现同一错误，将 `compose.app.yml` 中的 `ADMIN_PASSWORD: ${ADMIN_PASSWORD:?Run bash deploy.sh init first}` 更新为 `ADMIN_PASSWORD: ${ADMIN_PASSWORD:-}` 后重试即可，无需重新构建镜像。数据库/Redis 密码及 JWT/TOTP 密钥仍需提供原有值。

```bash
# 只启动/重建所选应用，基础服务必须已健康
bash deploy.sh up master
bash deploy.sh up slave

# 停止一个不会停止另一个
bash deploy.sh stop master
bash deploy.sh stop slave

# 只重启已有容器，不应用新的镜像或 .env 配置
bash deploy.sh restart master
bash deploy.sh restart slave

# 跟踪日志，Ctrl+C 只退出查看
bash deploy.sh logs master
bash deploy.sh logs slave
bash deploy.sh logs infra

# 停止两个应用，保留数据库、Redis 和所有卷
bash deploy.sh stop all
```

如果服务器上的旧版 `deploy.sh stop master` 被 `ADMIN_PASSWORD is missing a value` 阻断，可以先对确认的 master 容器执行 `docker stop --timeout 60 sub2api-ray-master-master-1`。此命令不展开 Compose 配置；之后更新 `deploy.sh` 即可正常使用上述管理命令。

改变某个应用镜像或应用环境变量后，使用 `up master` 或 `up slave` 应用配置。单实例命令只读取基础服务的健康状态，**不会自动调用 `infra-up`**。

启动等待默认 600 秒，首次迁移耗时较长时可以增加：

```bash
RAY_WAIT_TIMEOUT=1200 bash deploy.sh up master
```

## 更新其中一个应用

先备份共享数据库，再更新源码。新旧版本必须能同时使用同一份数据库结构。

```bash
cd /你的路径/sub2api/deploy-ray
bash deploy.sh backup

# 示例：保留默认 slave 镜像的旧版本标签
docker image tag sub2api-ray:slave sub2api-ray:slave-before-update

cd ..
git switch ray
git pull --ff-only origin ray
cd deploy-ray

bash deploy.sh build slave
bash deploy.sh up slave
curl -fsS http://127.0.0.1:8081/health

# 验证后再更新 master
bash deploy.sh build master
bash deploy.sh up master
```

`build slave` 只更新 `SLAVE_IMAGE` 对应的本地镜像标签；不会重启任何容器。`build all` 构建一次，再将同一镜像标记为两个实例的镜像。若使用自定义版本标签，更新 `.env` 中对应的 `MASTER_IMAGE`/`SLAVE_IMAGE`，并为旧镜像保留独立标签。

为保持镜像更新独立，请让 `MASTER_IMAGE` 和 `SLAVE_IMAGE` 使用不同标签；不要把两者改成同一个标签。

**共享数据库的 schema 迁移会影响两个应用。** 不能将连着生产数据库的 slave 当作隔离的数据库升级测试环境。不兼容迁移应在维护窗口停止两个应用并按版本要求升级；只回退 Docker 镜像不会回退数据库结构。

持续维护本分支时，从源码构建并部署镜像；使用上游预构建镜像或程序内的上游更新功能，可能替换掉 `ray` 专有功能。

## 配置与持久化

- `.env.example` 列出可调整配置，实际部署使用 `.env`。`BIND_HOST=127.0.0.1` 可用于只允许本机反向代理访问。
- 数据库默认最大连接数 200，每个应用池默认最大 50；调整时按两个应用和后台任务的连接总和计算。
- 两边必须使用相同的 `JWT_SECRET`、`TOTP_ENCRYPTION_KEY`、数据库参数、Redis 密码及 `REDIS_DB`。
- PostgreSQL 显式设置 `PGDATA=/var/lib/postgresql/data`，避免 PostgreSQL 18 数据落入未挂载的位置；Redis 开启 AOF 持久化。
- Redis 将容器 `6379` 映射到宿主机所有接口的 `6379` 端口，连接仍需 `REDIS_PASSWORD`；应用继续通过共享网络连接 `ray-redis:6379`。
- `/app/data` 分别存放在两个应用自己的卷中，不共享配置文件写入。需要跨实例访问的上传文件/本地资源应另外配置共享对象存储或专用共享目录。
- 应用文件日志挂载到宿主机 `deploy-ray/data/<master|slave>/logs/sub2api.log`，两个实例分开存放，`up` 会自动创建目录。宿主机日志由容器 entrypoint 交给 `sub2api`（uid 1000）写入；`deploy.sh logs` 看的是容器 stdout，与此文件是两份独立记录。`data/` 已被 Git 忽略，日志轮转沿用程序默认（100 MB × 10 份 / 7 天 / gzip）。升级到该挂载方式后，旧版本写在 `master_data`/`slave_data` 卷内 `logs/` 的历史文件会被新挂载遮住；需要保留时先在卷内备份。
- 共享密钥、数据库/Redis 密码变更需要协调两实例和基础服务。不要仅修改 `.env` 就认为已有数据库用户密码也会自动修改。
- 默认固定项目名和网络名适用于同一 Docker 主机的一套双实例部署。迁移目录不改变卷名；不要在同一主机再用相同名称部署另一套环境。

备份命令：

```bash
bash deploy.sh backup
```

文件保存在 `deploy-ray/backups/`，采用 `pg_dump -Fc` 格式。备份只包含 PostgreSQL；另行保管 `.env`、需要保留的应用卷和 Redis 数据。需要恢复时先停止两个应用，再使用 `pg_restore` 对共享数据库操作，确认恢复完成后逐个启动应用。

脚本不提供删除数据卷的命令。需要停止基础服务时，先停两个应用，再显式执行：

```bash
bash deploy.sh stop all
docker compose --project-name sub2api-ray-infra --env-file .env -f compose.infra.yml stop

# 恢复
bash deploy.sh infra-up
bash deploy.sh up master
bash deploy.sh up slave
```

不要对共享 Redis 执行 `FLUSHALL`，也不要在需要保留数据时运行 `docker compose down -v`。

## 文件与验证

- `compose.infra.yml`：共享 PostgreSQL、Redis、网络和持久化卷。
- `compose.build.yml`：独立构建定义，只包含镜像标签、源码路径和构建参数，无运行密钥要求。
- `compose.app.yml`：两个应用的公共配置、独立端口及独立数据卷。
- `deploy.sh`：初始化、构建、独立启停、日志、健康检查、备份。
- `tests/test_deploy.py`：使用 Docker 命令替身验证脚本不会误操作另一实例/基础服务，不创建真实容器。

```bash
bash -n deploy.sh
python3 -m unittest discover -s tests -v
bash deploy.sh check
```

`check` 使用真实 Compose 解析器校验配置，并且不输出展开后的密码。构建或启动失败时先查看对应实例日志；当前脚本不会自动删除卷或重置数据来恢复。
