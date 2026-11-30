from decimal import Decimal
from unittest.mock import MagicMock

import pytest
from botocore.exceptions import ClientError, EndpointConnectionError

from app import create_app, decode_cursor, encode_cursor, to_json
from validation import validate_volunteer

VALID = {"name": "Maria", "email": "Maria@Email.com", "ngo_id": 1}


@pytest.fixture
def table():
    t = MagicMock()
    t.name = "SolidaryTechVolunteers"
    return t


@pytest.fixture
def client(table):
    return create_app(table=table).test_client()


def test_healthz(client):
    assert client.get("/healthz").status_code == 200


def test_readyz_ok(client, table):
    assert client.get("/readyz").status_code == 200
    table.meta.client.describe_table.assert_called_once_with(TableName="SolidaryTechVolunteers")


def test_readyz_dynamodb_down(client, table):
    table.meta.client.describe_table.side_effect = EndpointConnectionError(endpoint_url="http://x")
    assert client.get("/readyz").status_code == 503


def test_register_ok(client, table):
    resp = client.post("/volunteers", json=VALID)
    assert resp.status_code == 201
    item = table.put_item.call_args.kwargs["Item"]
    assert item["email"] == "maria@email.com"
    assert item["ngo_id"] == 1
    assert "T" in item["registered_at"]  # ISO-8601


def test_server_timing_header(client, table):
    resp = client.post("/volunteers", json=VALID)
    assert resp.headers["Server-Timing"].startswith('dynamodb;desc="put-item";dur=')
    table.query.return_value = {"Items": []}
    resp = client.get("/volunteers/1")
    assert resp.headers["Server-Timing"].startswith('dynamodb;desc="query-gsi";dur=')


def test_register_invalid_json(client):
    resp = client.post("/volunteers", data="{", content_type="application/json")
    assert resp.status_code == 400
    assert resp.is_json


def test_register_validation(client, table):
    resp = client.post("/volunteers", json={"name": " ", "email": "x", "ngo_id": "abc"})
    assert resp.status_code == 422
    assert set(resp.get_json()["details"]) == {"name", "email", "ngo_id"}
    table.put_item.assert_not_called()


def test_register_dynamodb_error_returns_503(client, table):
    table.put_item.side_effect = ClientError({"Error": {"Code": "ProvisionedThroughputExceededException"}}, "PutItem")
    assert client.post("/volunteers", json=VALID).status_code == 503


def test_list_uses_gsi_query_and_paginates(client, table):
    table.query.return_value = {
        "Items": [{"volunteer_id": "v1", "ngo_id": Decimal("1"), "name": "Maria"}],
        "LastEvaluatedKey": {"volunteer_id": "v1", "ngo_id": Decimal("1")},
    }
    resp = client.get("/volunteers/1?limit=1")
    assert resp.status_code == 200
    assert resp.get_json() == [{"volunteer_id": "v1", "ngo_id": 1, "name": "Maria"}]

    kwargs = table.query.call_args.kwargs
    assert kwargs["IndexName"] == "ngo_id-index"
    assert kwargs["Limit"] == 1
    table.scan.assert_not_called()

    cursor = resp.headers["X-Next-Cursor"]
    client.get(f"/volunteers/1?cursor={cursor}")
    assert table.query.call_args.kwargs["ExclusiveStartKey"] == {"volunteer_id": "v1", "ngo_id": 1}


def test_list_invalid_params(client):
    assert client.get("/volunteers/1?limit=0").status_code == 400
    assert client.get("/volunteers/1?limit=101").status_code == 400
    assert client.get("/volunteers/1?cursor=@@@").status_code == 400


def test_helpers():
    assert to_json({"a": Decimal("2"), "b": [Decimal("1.5")]}) == {"a": 2, "b": [1.5]}
    key = {"volunteer_id": "v", "ngo_id": Decimal("3")}
    assert decode_cursor(encode_cursor(key)) == {"volunteer_id": "v", "ngo_id": 3}


def test_validation_rules():
    clean, errors = validate_volunteer(VALID)
    assert errors == {}
    assert clean["email"] == "maria@email.com"
    for bad in (True, 0, -1, "1", 1.5, None):
        _, errors = validate_volunteer({**VALID, "ngo_id": bad})
        assert "ngo_id" in errors, bad
