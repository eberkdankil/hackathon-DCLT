from datetime import datetime, timezone
from unittest.mock import MagicMock

import psycopg2
import pytest

from app import create_app
from validation import validate_ngo

ROW = {
    "id": 1, "name": "Anjos de Patas", "email": "contato@anjos.org",
    "cause": "Proteção Animal", "city": "Osasco",
    "created_at": datetime(2026, 11, 22, tzinfo=timezone.utc),
}
VALID = {"name": "ONG X", "email": "X@Ong.org", "cause": "Educação", "city": "Osasco"}


class FakeCache:
    def __init__(self, data=None):
        self.data = dict(data or {})
        self.deleted = []

    def get(self, key):
        return self.data.get(key)

    def set(self, key, value, ttl):
        self.data[key] = value

    def delete(self, *keys):
        self.deleted.extend(keys)


def make_pool(cursor=None, getconn_error=None):
    pool = MagicMock()
    conn = MagicMock()
    conn.closed = 0
    cur = cursor or MagicMock()
    conn.cursor.return_value.__enter__.return_value = cur
    if getconn_error:
        pool.getconn.side_effect = getconn_error
    else:
        pool.getconn.return_value = conn
    return pool, conn, cur


@pytest.fixture
def setup():
    def _setup(cursor=None, cache=None, getconn_error=None):
        pool, conn, cur = make_pool(cursor, getconn_error)
        cache = cache or FakeCache()
        app = create_app(pool=pool, cache=cache)
        return app.test_client(), pool, conn, cur, cache
    return _setup


def test_healthz(setup):
    client, *_ = setup()
    assert client.get("/healthz").status_code == 200


def test_readyz_ok(setup):
    client, *_ = setup()
    assert client.get("/readyz").status_code == 200


def test_readyz_db_down(setup):
    client, *_ = setup(getconn_error=psycopg2.OperationalError("down"))
    resp = client.get("/readyz")
    assert resp.status_code == 503
    assert resp.get_json()["database"] == "down"


def test_create_invalid_json_returns_json_400(setup):
    client, *_ = setup()
    resp = client.post("/ngos", data="nao-json", content_type="application/json")
    assert resp.status_code == 400
    assert resp.is_json


def test_create_validation_error(setup):
    client, pool, *_ = setup()
    resp = client.post("/ngos", json={"name": "", "email": "invalido"})
    assert resp.status_code == 422
    details = resp.get_json()["details"]
    assert {"name", "email", "cause", "city"} <= details.keys()
    pool.getconn.assert_not_called()


def test_create_ok_invalidates_list_cache(setup):
    client, _, conn, cur, cache = setup()
    cur.fetchone.return_value = {**ROW, "email": "x@ong.org"}
    resp = client.post("/ngos", json=VALID)
    assert resp.status_code == 201
    assert resp.get_json()["created_at"] == "2026-11-22T00:00:00+00:00"
    conn.commit.assert_called_once()
    assert "ngo:list" in cache.deleted
    # e-mail normalizado para minúsculas
    assert cur.execute.call_args.args[1][1] == "x@ong.org"


def test_create_duplicate_email(setup):
    cur = MagicMock()
    cur.execute.side_effect = psycopg2.IntegrityError("dup")
    client, _, conn, _, _ = setup(cursor=cur)
    resp = client.post("/ngos", json=VALID)
    assert resp.status_code == 409
    conn.rollback.assert_called_once()


def test_get_ngo_cache_hit_skips_db(setup):
    client, pool, *_ = setup(cache=FakeCache({"ngo:1": {"id": 1, "name": "cache"}}))
    resp = client.get("/ngos/1")
    assert resp.status_code == 200
    assert resp.get_json()["name"] == "cache"
    pool.getconn.assert_not_called()


def test_get_ngo_miss_populates_cache(setup):
    client, _, _, cur, cache = setup()
    cur.fetchone.return_value = ROW
    assert client.get("/ngos/1").status_code == 200
    assert cache.data["ngo:1"]["name"] == "Anjos de Patas"


def test_server_timing_header_describes_hops(setup):
    client, _, _, cur, _ = setup()
    cur.fetchone.return_value = ROW
    miss = client.get("/ngos/1").headers["Server-Timing"]
    assert miss.startswith('redis;desc="cache-miss";dur=')
    assert 'postgres;desc="select"' in miss
    assert 'redis;desc="cache-store"' in miss

    hit = client.get("/ngos/1").headers["Server-Timing"]
    assert hit.startswith('redis;desc="cache-hit"')
    assert "postgres" not in hit


def test_get_ngo_not_found(setup):
    client, _, _, cur, cache = setup()
    cur.fetchone.return_value = None
    resp = client.get("/ngos/99")
    assert resp.status_code == 404
    assert "ngo:99" not in cache.data


def test_list_invalid_params(setup):
    client, *_ = setup()
    for q in ("limit=0", "limit=abc", "limit=501", "before=-1"):
        assert client.get(f"/ngos?{q}").status_code == 400, q


def test_unknown_route_returns_json_404(setup):
    client, *_ = setup()
    resp = client.get("/nao-existe")
    assert resp.status_code == 404
    assert resp.is_json


def test_validate_ngo_rules():
    clean, errors = validate_ngo({**VALID, "name": "  ONG  "})
    assert errors == {}
    assert clean["name"] == "ONG"
    assert clean["email"] == "x@ong.org"

    _, errors = validate_ngo({**VALID, "name": "a" * 151, "city": 123})
    assert set(errors) == {"name", "city"}

    _, errors = validate_ngo([1, 2])
    assert "body" in errors
