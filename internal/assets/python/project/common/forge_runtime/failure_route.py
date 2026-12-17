"""Decides where a run goes when a step fails: on_fail "route(<id>)" opens only the edge to that failure step."""

_ROUTE_PREFIX = "route("
_ROUTE_SUFFIX = ")"
CODES_WITHOUT_ROUTE = ("awaiting_approval", "budget_exceeded", "run_cancelled", "simulated_kill")


def route_target_of(definition):
    """Returns <id> of on_fail "route(<id>)", or None for blank and stop."""
    on_fail = definition.get("on_fail") or ""
    if not on_fail.startswith(_ROUTE_PREFIX) or not on_fail.endswith(_ROUTE_SUFFIX):
        return None
    return on_fail[len(_ROUTE_PREFIX) : len(on_fail) - len(_ROUTE_SUFFIX)]


def failure_route_of(definition, error_code):
    """Returns the failure step to run for an error with this code, or None when the run stops."""
    if error_code in CODES_WITHOUT_ROUTE:
        return None
    return route_target_of(definition)
