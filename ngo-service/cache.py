"""Cache opcional em Redis (ElastiCache). Falhas do Redis nunca derrubam a requisição."""

import json
import logging

import redis

log = logging.getLogger(__name__)


class NullCache:
    """Usado quando REDIS_URL não está definida."""

    enabled = False

    def get(self, key):
        return None

    def set(self, key, value, ttl):
        pass

    def delete(self, *keys):
        pass


class RedisCache:
    enabled = True

    def __init__(self, client: redis.Redis):
        self.client = client

    def get(self, key):
        try:
            raw = self.client.get(key)
            return json.loads(raw) if raw else None
        except (redis.RedisError, ValueError) as e:
            log.warning("cache indisponível (get)", extra={"key": key, "error": str(e)})
            return None

    def set(self, key, value, ttl):
        try:
            self.client.setex(key, ttl, json.dumps(value, default=str))
        except redis.RedisError as e:
            log.warning("cache indisponível (set)", extra={"key": key, "error": str(e)})

    def delete(self, *keys):
        try:
            self.client.delete(*keys)
        except redis.RedisError as e:
            log.warning("cache indisponível (delete)", extra={"keys": keys, "error": str(e)})


def build_cache(url):
    if not url:
        log.warning("REDIS_URL não definida: cache desativado")
        return NullCache()
    client = redis.Redis.from_url(url, socket_timeout=0.3, socket_connect_timeout=0.3)
    log.info("cache Redis habilitado")
    return RedisCache(client)
