"""The one door every write passes through.

An exported project only runs live, so the gate checks the request and then calls the node's connector exactly
once. It neither retries nor checks idempotency: run_node puts the idempotency store around it.
"""

from .errors import EffectGateError
from .files import NODE_ID_PATTERN, RUN_ID_PATTERN, is_blank_text, is_json_value

_WRITE_EFFECTS = ("write", "external_write")


class EffectGate:
    """Sends a write through the connector the registry starts for it.

    perform(request) takes a dict with run_id, node_id, connector, operation, effects, payload, idempotency_key
    and returns {"mode": "live", "status": "performed", "result": <connector result>}.
    """

    mode = "live"

    def __init__(self, connectors):
        self.connectors = connectors

    def perform(self, request):
        _require_valid_write_request(request)
        connector = self.connectors.get(request["connector"])
        if connector.name != request["connector"]:
            raise EffectGateError(
                "connector_mismatch",
                f"node {request['node_id']} writes through {request['connector']}, but the gate holds {connector.name}",
            )
        result = connector.call(request["operation"], request["payload"], idempotency_key=request["idempotency_key"])
        return {"mode": "live", "status": "performed", "result": result}


def _require_valid_write_request(request):
    if request.get("effects") not in _WRITE_EFFECTS:
        raise EffectGateError("not_a_write", 'the effect gate only passes effects "write" and "external_write"')
    if not isinstance(request.get("run_id"), str) or RUN_ID_PATTERN.match(request["run_id"]) is None:
        raise _invalid_request("run_id")
    if not isinstance(request.get("node_id"), str) or NODE_ID_PATTERN.match(request["node_id"]) is None:
        raise _invalid_request("node_id")
    for field in ("connector", "operation", "idempotency_key"):
        if is_blank_text(request.get(field)):
            raise _invalid_request(field)
    if not is_json_value(request.get("payload")):
        raise _invalid_request("payload")


def _invalid_request(field):
    return EffectGateError("invalid_request", f"effect request field {field} is missing or not valid")
