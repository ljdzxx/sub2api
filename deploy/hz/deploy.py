#!/usr/bin/env python3
"""Build and deploy the hz-sub2api instance on its Linux Docker host."""

import argparse
import configparser
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
from urllib.parse import unquote, urlsplit


DIRECTORY = Path(__file__).resolve().parent
ENV_FILE = DIRECTORY / ".env"
SERVICE = "hz-sub2api"


def init():
    template = (DIRECTORY / ".env.example").read_text(encoding="utf-8")
    for placeholder in ("generate-admin-password", "generate-jwt-secret", "generate-totp-key"):
        template = template.replace("<" + placeholder + ">", secrets.token_hex(32))
    os.umask(0o077)
    with ENV_FILE.open("x", encoding="utf-8") as output:
        output.write(template)
    print("已生成 .env，请填写 PostgreSQL 和 Redis 的现有密码，并确认管理员邮箱。")


def read_settings():
    parser = configparser.ConfigParser(interpolation=None, delimiters=("=",))
    parser.optionxform = str
    parser.read_string("[hz]\n" + ENV_FILE.read_text(encoding="utf-8"))
    settings = dict(parser["hz"])
    for key in ("POSTGRES_CONTAINER", "POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB",
                "DATABASE_PORT", "HOST_PORT", "ADMIN_EMAIL", "ADMIN_PASSWORD", "JWT_SECRET",
                "TOTP_ENCRYPTION_KEY", "REDIS_CONN_STRING"):
        if not settings.get(key) or re.fullmatch(r"<[^>]*>", settings[key]):
            raise ValueError(f"请在 .env 中填写 {key}")
    if not re.fullmatch(r"hz-[a-z0-9_-]{1,60}", settings["POSTGRES_DB"]):
        raise ValueError("POSTGRES_DB 需为 hz- 开头的独立数据库名（最多 63 字节）")

    # Compose and psql receive raw passwords. Only the URI uses percent encoding.
    try:
        redis = urlsplit(settings.pop("REDIS_CONN_STRING"))
        port = redis.port or 6379
        password = unquote(redis.password or "", errors="strict")
        if (redis.scheme != "redis" or not redis.hostname or redis.username
                or not password or password == "<my-redis-password>"
                or redis.path != "/2" or redis.query or redis.fragment):
            raise ValueError()
    except (ValueError, UnicodeError):
        raise ValueError("请填写有效的 REDIS_CONN_STRING，格式为 redis://:密码@主机:端口/2") from None
    settings.update(REDIS_HOST=redis.hostname, REDIS_PORT=str(port), REDIS_PASSWORD=password,
                    REDIS_DB=redis.path[1:])
    return settings


def postgres_network(settings):
    names = subprocess.check_output(
        ["docker", "inspect", "--type", "container", "--format",
         "{{range $name, $_ := .NetworkSettings.Networks}}{{println $name}}{{end}}",
         settings["POSTGRES_CONTAINER"]], text=True,
    ).split()
    networks = [name for name in names if name not in ("bridge", "host", "none")]
    selected = settings.get("POSTGRES_NETWORK")
    if selected and selected in networks:
        return selected
    if not selected and len(networks) == 1:
        return networks[0]
    raise ValueError("请在 .env 的 POSTGRES_NETWORK 中选择 PostgreSQL 所在的网络：" +
                     ", ".join(networks))


def deploy():
    settings = read_settings()
    settings["POSTGRES_NETWORK"] = postgres_network(settings)
    env = {**os.environ, **settings}
    compose = ["docker", "compose", "--project-name", SERVICE, "--env-file", os.devnull,
               "-f", str(DIRECTORY / "compose.yml")]
    subprocess.run(compose + ["config", "--quiet"], env=env, check=True)
    subprocess.run(compose + ["build", SERVICE], env=env, check=True)

    # The session lock serializes simultaneous creates. %I quotes the hyphenated name.
    sql = r"""SELECT pg_advisory_lock(hashtext(:'dbname'));
SELECT format('CREATE DATABASE %I OWNER %I', :'dbname', current_user)
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'dbname') \gexec
"""
    subprocess.run(
        ["docker", "exec", "-i", "-e", "PGPASSWORD", settings["POSTGRES_CONTAINER"],
         "psql", "-X", "-w", "-h", "127.0.0.1", "-p", settings["DATABASE_PORT"],
         "-U", settings["POSTGRES_USER"], "-d", "postgres", "-v", "ON_ERROR_STOP=1",
         "-v", "dbname=" + settings["POSTGRES_DB"]],
        input=sql, text=True, env={**os.environ, "PGPASSWORD": settings["POSTGRES_PASSWORD"]},
        check=True,
    )
    subprocess.run(compose + ["up", "-d", "--no-build", "--pull", "never",
                              "--wait", "--wait-timeout", "300", SERVICE],
                   env=env, check=True)
    print(f"hz-sub2api 已通过容器健康检查，宿主机端口为 {settings['HOST_PORT']}。")


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("action", choices=("init", "up"))
    try:
        if cli.parse_args().action == "init":
            init()
        else:
            deploy()
    except FileExistsError:
        sys.exit(".env 已存在，请直接编辑现有文件。")
    except configparser.Error:
        sys.exit(".env 格式错误，请对照 .env.example 检查字段和重复项。")
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        sys.exit(str(error))
