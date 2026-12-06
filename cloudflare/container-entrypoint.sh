#!/bin/sh
set -eu

# 启动容器内本地 Valkey（仅监听回环、无持久化、限制 64MB 内存并启用 LRU 淘汰）。
valkey-server \
  --bind 127.0.0.1 \
  --port 6379 \
  --protected-mode yes \
  --daemonize yes \
  --pidfile /tmp/valkey.pid \
  --logfile "" \
  --save "" \
  --appendonly no \
  --maxmemory 64mb \
  --maxmemory-policy allkeys-lru \
  --dir /tmp

# 等待本地 Valkey 就绪（最多 5 秒）
i=0
while [ "$i" -lt 50 ]; do
  if [ "$(valkey-cli -h 127.0.0.1 -p 6379 ping 2>/dev/null || true)" = "PONG" ]; then
    break
  fi
  i=$((i + 1))
  sleep 0.1
done

if [ "$(valkey-cli -h 127.0.0.1 -p 6379 ping 2>/dev/null || true)" != "PONG" ]; then
  echo "local valkey failed to become ready on 127.0.0.1:6379" >&2
  exit 1
fi

# 覆写 Redis 连接环境变量为本地回环实例（unset 清除旧凭据以兼容 Viper AllowEmptyEnv=false）
unset REDIS_PASSWORD QUEUE_PASSWORD
export REDIS_ENABLED="true"
export REDIS_HOST="127.0.0.1"
export REDIS_PORT="6379"
export REDIS_DB="0"
# Cloudflare 仅运行 -mode=api 无独立 Asynq Worker，关闭队列防止任务在本地内存堆积
export QUEUE_ENABLED="false"

exec "$@"
